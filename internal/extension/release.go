package extension

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/bestruirui/octopus/internal/model"
	"gorm.io/gorm"
)

// writeAndPublish 串行准备管理写入；提交前完成候选快照，提交后没有可取消的重载窗口。
func (m *Manager) writeAndPublish(ctx context.Context, strictID string, apply func(*gorm.DB) error, metadataOnly ...bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopped {
		return fmt.Errorf("extension manager is stopped")
	}
	var next *Snapshot
	err := m.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 先锁共享修订，再锁实例/绑定，避免跨实例写入得到混合快照或锁序反转。
		if err := advanceRuntimeRevision(tx); err != nil {
			return err
		}
		if err := apply(tx); err != nil {
			return err
		}
		var err error
		next, err = m.buildSnapshot(ctx, tx, strictID, metadataOnly...)
		return err
	})
	if err != nil {
		m.pruneCompileCacheLocked(m.Snapshot())
		return err
	}
	m.publishSnapshotLocked(next, metadataOnly...)
	return nil
}

// 安装字段不变；离开版本时记录最后生效配置与授权，用于配置回滚及历史审计。
func preserveReleaseState(tx *gorm.DB, rec *model.Extension) error {
	return tx.Model(&model.ExtensionRelease{}).
		Where("extension_id = ? AND version = ?", rec.ID, rec.Version).
		Updates(map[string]any{
			"effective_config_json":              rec.ConfigJSON,
			"effective_granted_permissions_json": rec.GrantedPermissionsJSON,
		}).Error
}

// 私有 KV 不随版本回退；改变声明的状态格式必须显式兼容已存格式，不运行包内迁移。
func validateStateCompatibility(tx *gorm.DB, current *model.Extension, target *Manifest) error {
	var old Manifest
	if current.ID != "" {
		if err := json.Unmarshal([]byte(current.ManifestJSON), &old); err != nil {
			return err
		}
	}
	if old.StateSchemaVersion == target.StateSchemaVersion {
		return nil
	}
	var count int64
	if err := tx.Model(&model.ExtensionKV{}).Where("extension_id = ?", target.Metadata.ID).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 && !slices.Contains(target.CompatibleStateVersions, old.StateSchemaVersion) {
		return fmt.Errorf("state schema %q is not compatible with %q; private state is not rolled back", target.StateSchemaVersion, old.StateSchemaVersion)
	}
	return nil
}

// prepareRelease 复用隔离试运行，始终使用候选配置、权限和被摘要的入口，不读取活动版本。
func (m *Manager) prepareRelease(ctx context.Context, pkg *ScannedPackage, perms PermissionSet, cfg map[string]any, trials []DryRunInput) error {
	if err := validateUIClient(pkg); err != nil {
		return err
	}
	if !pkg.HasServerCode {
		if len(trials) != 0 {
			return fmt.Errorf("extension has no server javascript entrypoint")
		}
		return nil
	}
	compiled, err := CompileJavaScript(pkg.Manifest, pkg.entrypointSource(), pkg.ContentDigest)
	if err != nil {
		return err
	}
	if len(trials) > 32 {
		return fmt.Errorf("at most 32 release trial runs are allowed")
	}
	if len(trials) == 0 {
		// 冒烟请求同时包含请求、响应和流片段字段，不使用真实流量或生产状态。
		for _, hook := range pkg.Manifest.Hooks {
			trials = append(trials, DryRunInput{
				Stage: string(hook), Protocol: "openai/chat_completions", RequestModel: "staging",
				ChannelID: 1, GroupID: 1,
				Body: `{"model":"staging","stream":false,"messages":[{"role":"user","content":"staging"}],"choices":[{"index":0,"message":{"role":"assistant","content":"staging"},"delta":{"content":"staging"}}]}`,
			})
		}
	}
	trialKV := newReleaseTrialKV(pkg.ID)
	for i, trial := range trials {
		hook := Hook(strings.TrimSpace(trial.Stage))
		if hook == "" {
			hook = HookBeforeDispatch
		}
		if err := ValidateHook(hook); err != nil {
			return err
		}
		if !compiled.DeclaredHooks[hook] {
			return fmt.Errorf("trial run %d: hook %q is not declared", i+1, hook)
		}
		if len(trial.Body) > MaxJSONBytes {
			return fmt.Errorf("trial run %d: body exceeds host limit", i+1)
		}
		trial.ExtensionID, trial.Version = pkg.ID, pkg.Version
		trial.RecordAudit = false
		res, err := m.runPreparedDryRun(ctx, trial, hook, compiled, perms, cfg, pkg.Version, &trialKV)
		if err != nil {
			return fmt.Errorf("trial run %d: %w", i+1, err)
		}
		if res.Error != "" || res.PatchError != "" {
			return fmt.Errorf("trial run %d (%s): %s %s", i+1, hook, res.Error, res.PatchError)
		}
	}
	m.compileCache[pkg.ID+"@"+pkg.Version+"#"+pkg.ContentDigest] = compiled
	return nil
}

// 发布试运行共享一次准备内的空 KV，保留授权接口及版本/TTL语义，不连接生产数据库。
func newReleaseTrialKV(extensionID string) HostCallbacks {
	rows := make(map[[2]string]model.ExtensionKV)
	live := func(row model.ExtensionKV, now int64) bool {
		return row.Version > 0 && (row.ExpiresAt == nil || *row.ExpiresAt > now)
	}
	write := func(ctx context.Context, scope, key string, expected *int64, value any, ttlSeconds int64) (bool, int64, error) {
		if err := ctx.Err(); err != nil {
			return false, 0, err
		}
		if err := validateKVIdentifiers(extensionID, scope, key); err != nil {
			return false, 0, err
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return false, 0, err
		}
		if len(raw) > MaxKVValueBytes {
			return false, 0, fmt.Errorf("kv value size %d exceeds limit %d", len(raw), MaxKVValueBytes)
		}
		id, now := [2]string{scope, key}, time.Now().Unix()
		row := rows[id]
		if !live(row, now) {
			if expected != nil && *expected != 0 {
				return false, 0, nil
			}
			count := 0
			for k, existing := range rows {
				if live(existing, now) {
					count++
				} else {
					// 与生产存储一样保留过期键的版本，只释放不再可读的值。
					existing.ValueJSON = ""
					rows[k] = existing
				}
			}
			if count >= MaxKVKeysPerExt {
				return false, 0, fmt.Errorf("kv key limit %d reached for extension %s", MaxKVKeysPerExt, extensionID)
			}
		} else if expected != nil && *expected != row.Version {
			return false, row.Version, nil
		}
		row.ValueJSON, row.Version, row.ExpiresAt = string(raw), row.Version+1, nil
		if ttlSeconds > 0 {
			expiresAt := now + ttlSeconds
			row.ExpiresAt = &expiresAt
		}
		rows[id] = row
		return true, row.Version, nil
	}
	return HostCallbacks{
		KVGet: func(ctx context.Context, scope, key string) (any, int64, bool, error) {
			if err := validateKVIdentifiers(extensionID, scope, key); err != nil {
				return nil, 0, false, err
			}
			row := rows[[2]string{scope, key}]
			if !live(row, time.Now().Unix()) {
				return nil, 0, false, nil
			}
			var value any
			if err := json.Unmarshal([]byte(row.ValueJSON), &value); err != nil {
				return nil, 0, false, err
			}
			return value, row.Version, true, nil
		},
		KVPut: func(ctx context.Context, scope, key string, value any, ttlSeconds int64) (int64, error) {
			_, version, err := write(ctx, scope, key, nil, value, ttlSeconds)
			return version, err
		},
		KVDelete: func(ctx context.Context, scope, key string) error {
			if err := validateKVIdentifiers(extensionID, scope, key); err != nil {
				return err
			}
			delete(rows, [2]string{scope, key})
			return nil
		},
		KVCAS: func(ctx context.Context, scope, key string, expectedVersion int64, value any, ttlSeconds int64) (bool, int64, error) {
			return write(ctx, scope, key, &expectedVersion, value, ttlSeconds)
		},
	}
}
