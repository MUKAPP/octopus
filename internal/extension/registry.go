package extension

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bestruirui/octopus/internal/extension/conversation"
	"github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/utils/log"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Options 配置扩展管理器的运行参数。
type Options struct {
	Dir                 string
	DisableExtensions   bool
	DisableUIExtensions bool
	DB                  *gorm.DB
	TaskScheduler       TaskScheduler
}

// ActiveExtension 是不可变快照中单个已加载扩展的只读视图。
type ActiveExtension struct {
	Record             model.Extension
	Manifest           *Manifest
	Compiled           *CompiledExtension
	GrantedPermissions PermissionSet
	InstanceConfig     map[string]any
	Available          bool
	UnavailableReason  string
}

// CompiledBinding 是不可变快照中预解析的绑定条目（按优先级稳定排序）。
type CompiledBinding struct {
	Record         model.ExtensionBinding
	Match          BindingMatch
	ConfigOverride map[string]any
	Quota          *QuotaConfig
	Extension      *ActiveExtension
	Priority       int
}

// Snapshot 是供在途请求无锁读取的不可变扩展运行时快照。
type Snapshot struct {
	Revision               int64
	DisableExtensions      bool
	DisableUIExtensions    bool
	Extensions             map[string]*ActiveExtension
	Bindings               []*CompiledBinding
	HasAnyActiveOrRequired bool
	HookActive             map[Hook]bool
	HasAnyQuotaBinding     bool
}

// HasHook 以 O(1) 判断快照中是否存在启用且申报了该 Hook 的扩展。
func (s *Snapshot) HasHook(h Hook) bool {
	if s == nil || s.DisableExtensions {
		return false
	}
	return s.HookActive[h]
}

// NeedsInboundConversation 判断是否存在任何启用且获授 conversation.read.inbound 的扩展。
func (s *Snapshot) NeedsInboundConversation() bool {
	if s == nil || s.DisableExtensions {
		return false
	}
	for _, ae := range s.Extensions {
		if ae.Available && ae.GrantedPermissions.Has(PermConversationReadInbound) {
			return true
		}
	}
	return false
}

// NeedsOutboundConversation 判断指定作用域下是否存在获授 conversation.read.outbound 的扩展。
func (s *Snapshot) NeedsOutboundConversation(scope BindingScope) bool {
	if s == nil || s.DisableExtensions {
		return false
	}
	for _, b := range s.Bindings {
		if !b.Record.Enabled || !b.Match.Matches(scope) {
			continue
		}
		if b.Extension != nil && b.Extension.Available && b.Extension.GrantedPermissions.Has(PermConversationReadOutbound) {
			return true
		}
	}
	return false
}

// HasRequiredBindingFor 判断当前作用域是否命中任何 required 绑定。
func (s *Snapshot) HasRequiredBindingFor(scope BindingScope) bool {
	if s == nil {
		return false
	}
	for _, b := range s.Bindings {
		if b.Record.Enabled && b.Record.Required && b.Match.Matches(scope) {
			return true
		}
	}
	return false
}

// HasCandidateWork 判断指定候选是否存在任何需预处理的绑定（Hook、required 或配额）。
func (s *Snapshot) HasCandidateWork(scope BindingScope) bool {
	if s == nil || !s.HasAnyActiveOrRequired {
		return false
	}
	for _, b := range s.Bindings {
		if !b.Record.Enabled || !b.Match.Matches(scope) {
			continue
		}
		if b.Record.Required {
			return true
		}
		if s.DisableExtensions {
			continue
		}
		if b.Quota != nil && b.Record.Mode == "enforce" {
			return true
		}
		if b.Extension != nil && b.Extension.Available && b.Extension.Compiled != nil {
			if b.Extension.Compiled.DeclaredHooks[HookBeforeCandidate] ||
				b.Extension.Compiled.DeclaredHooks[HookBeforeOutboundTransform] ||
				b.Extension.Compiled.DeclaredHooks[HookOnOutboundRequest] ||
				b.Extension.Compiled.DeclaredHooks[HookBeforeDispatch] ||
				b.Extension.Compiled.DeclaredHooks[HookOnAttemptFinished] ||
				b.Extension.Compiled.DeclaredHooks[HookOnSessionResolved] {
				return true
			}
		}
	}
	return false
}

// Manager 负责扩展包扫描、授权、热重载快照发布、绑定与状态/审计访问。
type Manager struct {
	mu                  sync.Mutex
	dir                 string
	disableExtensions   bool
	disableUIExtensions bool
	db                  *gorm.DB
	state               *StateStore
	audit               *AuditStore
	responseChain       *conversation.ResponseChainStore
	snapshot            atomic.Pointer[Snapshot]
	compileCache        map[string]*CompiledExtension
	revision            atomic.Int64
	scheduler           TaskScheduler
	scheduledTasks      map[string]string
}

var (
	defaultManagerMu sync.RWMutex
	defaultManager   *Manager
)

// Init 初始化全局扩展管理器并加载首批快照。
func Init(ctx context.Context, opts Options) (*Manager, error) {
	mgr, err := NewManager(ctx, opts)
	if err != nil {
		return nil, err
	}
	SetDefaultManager(mgr)
	return mgr, nil
}

// SetDefaultManager 替换全局默认扩展管理器（主要用于测试与启动阶段）。
func SetDefaultManager(m *Manager) {
	defaultManagerMu.Lock()
	defaultManager = m
	defaultManagerMu.Unlock()
}

// DefaultManager 返回当前全局默认扩展管理器（可能为 nil）。
func DefaultManager() *Manager {
	defaultManagerMu.RLock()
	m := defaultManager
	defaultManagerMu.RUnlock()
	return m
}

// Shutdown 停止由扩展管理器注册的全部动态后台任务。
func (m *Manager) Shutdown() {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.clearDynamicTasksLocked()
}

// Close 停止动态任务并清理全局引用。
func Close() error {
	defaultManagerMu.RLock()
	prev := defaultManager
	defaultManagerMu.RUnlock()
	if prev != nil {
		prev.Shutdown()
	}
	SetDefaultManager(nil)
	return nil
}

// NewManager 构造独立的扩展管理器实例并完成初始快照加载。
func NewManager(ctx context.Context, opts Options) (*Manager, error) {
	if opts.DB == nil {
		return nil, errors.New("extension manager requires database handle")
	}
	m := &Manager{
		dir:                 opts.Dir,
		disableExtensions:   opts.DisableExtensions,
		disableUIExtensions: opts.DisableUIExtensions,
		db:                  opts.DB,
		state:               NewStateStore(opts.DB),
		audit:               NewAuditStore(opts.DB),
		responseChain:       conversation.NewResponseChainStore(0, 0),
		compileCache:        make(map[string]*CompiledExtension),
		scheduler:           opts.TaskScheduler,
		scheduledTasks:      make(map[string]string),
	}
	if err := m.Reload(ctx); err != nil {
		return nil, err
	}
	return m, nil
}

// Dir 返回扩展包根目录路径。
func (m *Manager) Dir() string { return m.dir }

// DisableUIExtensions 返回启动参数是否禁用了 UI 扩展下发。
func (m *Manager) DisableUIExtensions() bool { return m.disableUIExtensions }

// Snapshot 返回当前活跃的不可变快照。
func (m *Manager) Snapshot() *Snapshot {
	if m == nil {
		return nil
	}
	return m.snapshot.Load()
}

// State 返回私有 KV 与配额账本存储。
func (m *Manager) State() *StateStore { return m.state }

// Audit 返回扩展审计存储。
func (m *Manager) Audit() *AuditStore { return m.audit }

// ResponseChain 返回用于追踪 previous_response_id 会话根的有界映射存储。
func (m *Manager) ResponseChain() *conversation.ResponseChainStore {
	if m == nil {
		return nil
	}
	return m.responseChain
}

// ReclaimExpiredLeases 回收已过期且未进入发送边界的配额预留。
func (m *Manager) ReclaimExpiredLeases(ctx context.Context) (int64, error) {
	if m == nil || m.state == nil {
		return 0, nil
	}
	return m.state.ReclaimExpiredLeases(ctx)
}

func (m *Manager) getOrCompileLocked(rec model.Extension, manifest *Manifest) (*CompiledExtension, error) {
	cacheKey := rec.ID + "@" + rec.Version + "#" + rec.ContentDigest
	if cached, ok := m.compileCache[cacheKey]; ok {
		return cached, nil
	}
	if m.dir == "" {
		return nil, errors.New("extensions directory is not configured")
	}
	// 重新校验磁盘包内容与安装时记录的摘要一致，防止同版本内容被静默篡改。
	scanned, err := ScanPackageDir(m.dir, rec.ID, rec.Version)
	if err != nil {
		return nil, fmt.Errorf("verify package %s/%s: %w", rec.ID, rec.Version, err)
	}
	if scanned.ContentDigest != rec.ContentDigest {
		return nil, fmt.Errorf("package digest mismatch for %s/%s", rec.ID, rec.Version)
	}
	src, err := ReadPackageEntrypoint(m.dir, rec.ID, rec.Version, manifest.Runtime.Entrypoint)
	if err != nil {
		return nil, fmt.Errorf("read entrypoint: %w", err)
	}
	compiled, err := CompileJavaScript(manifest, src, scanned.ContentDigest)
	if err != nil {
		return nil, err
	}
	m.compileCache[cacheKey] = compiled
	return compiled, nil
}

// Reload 从数据库和扩展目录重建不可变快照并原子切换，在途请求继续持旧快照运行。
func (m *Manager) Reload(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	var extRows []model.Extension
	if err := m.db.WithContext(ctx).Find(&extRows).Error; err != nil {
		return fmt.Errorf("load extensions: %w", err)
	}
	var bindRows []model.ExtensionBinding
	if err := m.db.WithContext(ctx).Find(&bindRows).Error; err != nil {
		return fmt.Errorf("load extension bindings: %w", err)
	}

	next := &Snapshot{
		Revision:            m.revision.Add(1),
		DisableExtensions:   m.disableExtensions,
		DisableUIExtensions: m.disableUIExtensions,
		Extensions:          make(map[string]*ActiveExtension, len(extRows)),
		HookActive:          make(map[Hook]bool),
	}

	for _, rec := range extRows {
		ae := &ActiveExtension{
			Record: rec,
		}
		var manifest Manifest
		if err := json.Unmarshal([]byte(rec.ManifestJSON), &manifest); err != nil {
			ae.UnavailableReason = "invalid_manifest_json"
			next.Extensions[rec.ID] = ae
			continue
		}
		ae.Manifest = &manifest

		var perms []Permission
		if rec.GrantedPermissionsJSON != "" {
			_ = json.Unmarshal([]byte(rec.GrantedPermissionsJSON), &perms)
		}
		ae.GrantedPermissions = NewPermissionSet(perms)

		if rec.ConfigJSON != "" {
			_ = json.Unmarshal([]byte(rec.ConfigJSON), &ae.InstanceConfig)
		}

		if rec.Enabled && !m.disableExtensions {
			if manifest.EffectiveRuntimeType() == "javascript" && manifest.Runtime.Entrypoint != "" {
				compiled, err := m.getOrCompileLocked(rec, &manifest)
				if err != nil {
					log.Warnf("extension %s@%s unavailable: %v", rec.ID, rec.Version, err)
					ae.UnavailableReason = "package_unavailable"
				} else {
					ae.Compiled = compiled
					ae.Available = true
					for h := range compiled.DeclaredHooks {
						next.HookActive[h] = true
					}
					next.HasAnyActiveOrRequired = true
				}
			} else {
				ae.Available = true
			}
		} else if !rec.Enabled {
			ae.UnavailableReason = "extension_disabled"
		} else {
			ae.UnavailableReason = "extensions_globally_disabled"
		}
		next.Extensions[rec.ID] = ae
	}

	bindings := make([]*CompiledBinding, 0, len(bindRows))
	for _, b := range bindRows {
		if !b.Enabled {
			continue
		}
		cb := &CompiledBinding{
			Record:    b,
			Extension: next.Extensions[b.ExtensionID],
			Priority:  DefaultPriority,
		}
		if cb.Extension != nil {
			cb.Priority = cb.Extension.Record.Priority
		}
		match, err := parseBindingMatch(b)
		if err != nil {
			log.Warnf("extension binding %d invalid match: %v", b.ID, err)
			continue
		}
		cb.Match = match
		if b.ConfigOverrideJSON != "" {
			_ = json.Unmarshal([]byte(b.ConfigOverrideJSON), &cb.ConfigOverride)
		}
		if b.QuotaJSON != "" {
			var q QuotaConfig
			if err := json.Unmarshal([]byte(b.QuotaJSON), &q); err == nil && q.Validate() == nil {
				cb.Quota = &q
				next.HasAnyQuotaBinding = true
				if b.Mode == "enforce" {
					next.HasAnyActiveOrRequired = true
				}
			} else {
				log.Warnf("extension binding %d invalid quota config", b.ID)
			}
		}
		if b.Required {
			next.HasAnyActiveOrRequired = true
		}
		bindings = append(bindings, cb)
	}

	slices.SortFunc(bindings, func(a, b *CompiledBinding) int {
		if a.Priority != b.Priority {
			return a.Priority - b.Priority
		}
		if a.Record.ExtensionID != b.Record.ExtensionID {
			return strings.Compare(a.Record.ExtensionID, b.Record.ExtensionID)
		}
		if a.Record.ID < b.Record.ID {
			return -1
		}
		if a.Record.ID > b.Record.ID {
			return 1
		}
		return 0
	})
	next.Bindings = bindings
	m.snapshot.Store(next)
	m.syncDynamicTasksLocked(next)
	return nil
}

func parseBindingMatch(b model.ExtensionBinding) (BindingMatch, error) {
	var match BindingMatch
	if b.MatchJSON != "" {
		if err := json.Unmarshal([]byte(b.MatchJSON), &match); err != nil {
			return match, err
		}
	}
	switch b.ScopeType {
	case "global", "":
	case "channel":
		id, err := strconv.Atoi(b.ScopeID)
		if err != nil || id <= 0 {
			return match, fmt.Errorf("invalid channel scope_id %q", b.ScopeID)
		}
		if !slices.Contains(match.ChannelIDs, id) {
			match.ChannelIDs = append(match.ChannelIDs, id)
		}
	case "group":
		id, err := strconv.Atoi(b.ScopeID)
		if err != nil || id <= 0 {
			return match, fmt.Errorf("invalid group scope_id %q", b.ScopeID)
		}
		if !slices.Contains(match.GroupIDs, id) {
			match.GroupIDs = append(match.GroupIDs, id)
		}
	case "api_key":
		id, err := strconv.Atoi(b.ScopeID)
		if err != nil || id <= 0 {
			return match, fmt.Errorf("invalid api_key scope_id %q", b.ScopeID)
		}
		if !slices.Contains(match.APIKeyIDs, id) {
			match.APIKeyIDs = append(match.APIKeyIDs, id)
		}
	case "model":
		if strings.TrimSpace(b.ScopeID) == "" {
			return match, errors.New("empty model scope_id")
		}
		if !slices.Contains(match.ModelNames, b.ScopeID) {
			match.ModelNames = append(match.ModelNames, b.ScopeID)
		}
	case "composite":
		if len(match.ChannelIDs) == 0 && len(match.GroupIDs) == 0 && len(match.ModelNames) == 0 && len(match.APIKeyIDs) == 0 {
			return match, errors.New("composite binding requires match_json filters")
		}
	default:
		return match, fmt.Errorf("unsupported scope_type %q", b.ScopeType)
	}
	return match, nil
}

// Scan 仅发现磁盘上的扩展包并计算摘要与权限清单，绝不启用或执行代码。
func (m *Manager) Scan() ([]ScannedPackage, []string, error) {
	return ScanDirectory(m.dir)
}

// InstallInput 定义安装或更新扩展版本的参数。
type InstallInput struct {
	ID                 string         `json:"id"`
	Version            string         `json:"version"`
	ExpectedDigest     string         `json:"expected_digest,omitempty"`
	GrantedPermissions []Permission   `json:"granted_permissions"`
	Config             map[string]any `json:"config,omitempty"`
	Enable             bool           `json:"enable"`
}

// Install 校验扩展包、摘要、权限并原子写入活动指针与发布历史。
func (m *Manager) Install(ctx context.Context, in InstallInput) (*model.Extension, error) {
	pkg, err := ScanPackageDir(m.dir, in.ID, in.Version)
	if err != nil {
		return nil, err
	}
	if in.ExpectedDigest != "" && in.ExpectedDigest != pkg.ContentDigest {
		return nil, fmt.Errorf("package digest mismatch: expected %s, got %s", in.ExpectedDigest, pkg.ContentDigest)
	}

	requestedSet := NewPermissionSet(pkg.Manifest.Permissions)
	grantedSet := NewPermissionSet(in.GrantedPermissions)
	for p := range grantedSet {
		if err := ValidatePermission(p); err != nil {
			return nil, err
		}
		if !requestedSet.Has(p) {
			return nil, fmt.Errorf("permission %q was not requested by manifest", p)
		}
	}

	mergedCfg := MergeConfig(pkg.Manifest.Config, in.Config, nil)
	if pkg.Manifest.ConfigSchema != nil {
		if err := ValidateConfig(pkg.Manifest.ConfigSchema, mergedCfg); err != nil {
			return nil, err
		}
	}
	cfgJSONBytes, err := json.Marshal(mergedCfg)
	if err != nil {
		return nil, err
	}
	permJSONBytes, err := json.Marshal(grantedSet.Slice())
	if err != nil {
		return nil, err
	}

	// 安装前先行试编译校验脚本语法与 export 契约（不执行任何 Hook）。
	if pkg.HasServerCode {
		src, err := ReadPackageEntrypoint(m.dir, pkg.ID, pkg.Version, pkg.Manifest.Runtime.Entrypoint)
		if err != nil {
			return nil, err
		}
		if _, err := CompileJavaScript(pkg.Manifest, src, pkg.ContentDigest); err != nil {
			return nil, err
		}
	}

	now := time.Now().Unix()
	var saved model.Extension
	err = m.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing model.Extension
		findErr := tx.Where("id = ?", pkg.ID).First(&existing).Error
		rev := int64(1)
		installedAt := now
		if findErr == nil {
			rev = existing.Revision + 1
			installedAt = existing.InstalledAt
		} else if !errors.Is(findErr, gorm.ErrRecordNotFound) {
			return findErr
		}

		saved = model.Extension{
			ID:                     pkg.ID,
			Name:                   pkg.Manifest.Metadata.Name,
			Version:                pkg.Version,
			Runtime:                pkg.Manifest.EffectiveRuntimeType(),
			Enabled:                in.Enable,
			Priority:               pkg.Manifest.EffectivePriority(),
			PackagePath:            pkg.PackagePath,
			ContentDigest:          pkg.ContentDigest,
			APIVersion:             pkg.Manifest.APIVersion,
			Revision:               rev,
			ManifestJSON:           pkg.ManifestJSON,
			ConfigJSON:             string(cfgJSONBytes),
			GrantedPermissionsJSON: string(permJSONBytes),
			ConfigSchemaVersion:    pkg.Manifest.ConfigSchemaVersion,
			InstalledAt:            installedAt,
			UpdatedAt:              now,
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "id"}},
			UpdateAll: true,
		}).Create(&saved).Error; err != nil {
			return err
		}
		// 旧版卸载可能遗留授权，重新安装不能恢复这些授权。
		if errors.Is(findErr, gorm.ErrRecordNotFound) {
			if err := revokeAllUIGrants(tx, pkg.ID); err != nil {
				return err
			}
		}

		release := model.ExtensionRelease{
			ExtensionID:            pkg.ID,
			Version:                pkg.Version,
			ContentDigest:          pkg.ContentDigest,
			PackagePath:            pkg.PackagePath,
			ManifestJSON:           pkg.ManifestJSON,
			ConfigJSON:             string(cfgJSONBytes),
			GrantedPermissionsJSON: string(permJSONBytes),
			Revision:               rev,
			CreatedAt:              now,
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "extension_id"}, {Name: "version"}},
			DoUpdates: clause.AssignmentColumns([]string{"config_json", "granted_permissions_json", "revision"}),
		}).Create(&release).Error; err != nil {
			return err
		}

		// 摘要只在首次发布时写入。冲突处理后读取该版本的实际摘要，
		// 卸载重装或并发安装遇到不同内容时，连同活动记录和配置一起回滚。
		var stored model.ExtensionRelease
		if err := tx.Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).
			Select("content_digest").Where("extension_id = ? AND version = ?", pkg.ID, pkg.Version).
			Take(&stored).Error; err != nil {
			return err
		}
		if stored.ContentDigest != pkg.ContentDigest {
			return fmt.Errorf("version %s already installed with different digest", pkg.Version)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := m.Reload(ctx); err != nil {
		return nil, err
	}
	return &saved, nil
}

// SetEnabled 启用或停用指定扩展并原子重载快照。
func (m *Manager) SetEnabled(ctx context.Context, id string, enabled bool) (*model.Extension, error) {
	var rec model.Extension
	if err := m.db.WithContext(ctx).Where("id = ?", id).First(&rec).Error; err != nil {
		return nil, err
	}
	rec.Enabled = enabled
	rec.Revision++
	rec.UpdatedAt = time.Now().Unix()
	if err := m.db.WithContext(ctx).Model(&model.Extension{}).Where("id = ?", id).
		Updates(map[string]any{"enabled": enabled, "revision": rec.Revision, "updated_at": rec.UpdatedAt}).Error; err != nil {
		return nil, err
	}
	if err := m.Reload(ctx); err != nil {
		return nil, err
	}
	return &rec, nil
}

// UpdateConfig 校验并更新扩展实例配置。
func (m *Manager) UpdateConfig(ctx context.Context, id string, cfg map[string]any) (*model.Extension, error) {
	var rec model.Extension
	if err := m.db.WithContext(ctx).Where("id = ?", id).First(&rec).Error; err != nil {
		return nil, err
	}
	var manifest Manifest
	if err := json.Unmarshal([]byte(rec.ManifestJSON), &manifest); err != nil {
		return nil, err
	}
	merged := MergeConfig(manifest.Config, cfg, nil)
	if manifest.ConfigSchema != nil {
		if err := ValidateConfig(manifest.ConfigSchema, merged); err != nil {
			return nil, err
		}
	}
	raw, err := json.Marshal(merged)
	if err != nil {
		return nil, err
	}
	rec.ConfigJSON = string(raw)
	rec.Revision++
	rec.UpdatedAt = time.Now().Unix()
	if err := m.db.WithContext(ctx).Model(&model.Extension{}).Where("id = ?", id).
		Updates(map[string]any{"config_json": rec.ConfigJSON, "revision": rec.Revision, "updated_at": rec.UpdatedAt}).Error; err != nil {
		return nil, err
	}
	if err := m.Reload(ctx); err != nil {
		return nil, err
	}
	return &rec, nil
}

// UpdatePermissions 显式更新已授予的后端权限（须为 Manifest 申请集合的子集）。
func (m *Manager) UpdatePermissions(ctx context.Context, id string, perms []Permission) (*model.Extension, error) {
	var rec model.Extension
	if err := m.db.WithContext(ctx).Where("id = ?", id).First(&rec).Error; err != nil {
		return nil, err
	}
	var manifest Manifest
	if err := json.Unmarshal([]byte(rec.ManifestJSON), &manifest); err != nil {
		return nil, err
	}
	requested := NewPermissionSet(manifest.Permissions)
	granted := NewPermissionSet(perms)
	for p := range granted {
		if err := ValidatePermission(p); err != nil {
			return nil, err
		}
		if !requested.Has(p) {
			return nil, fmt.Errorf("permission %q was not requested by manifest", p)
		}
	}
	raw, err := json.Marshal(granted.Slice())
	if err != nil {
		return nil, err
	}
	rec.GrantedPermissionsJSON = string(raw)
	rec.Revision++
	rec.UpdatedAt = time.Now().Unix()
	if err := m.db.WithContext(ctx).Model(&model.Extension{}).Where("id = ?", id).
		Updates(map[string]any{"granted_permissions_json": rec.GrantedPermissionsJSON, "revision": rec.Revision, "updated_at": rec.UpdatedAt}).Error; err != nil {
		return nil, err
	}
	if err := m.Reload(ctx); err != nil {
		return nil, err
	}
	return &rec, nil
}

// Rollback 将扩展活动指针回滚到指定历史发布版本（保留已消耗额度）。
func (m *Manager) Rollback(ctx context.Context, id, targetVersion string) (*model.Extension, error) {
	var release model.ExtensionRelease
	if err := m.db.WithContext(ctx).Where("extension_id = ? AND version = ?", id, targetVersion).First(&release).Error; err != nil {
		return nil, err
	}
	pkg, err := ScanPackageDir(m.dir, id, targetVersion)
	if err != nil {
		return nil, err
	}
	if pkg.ContentDigest != release.ContentDigest {
		return nil, fmt.Errorf("rollback package digest mismatch for %s@%s", id, targetVersion)
	}
	var rec model.Extension
	if err := m.db.WithContext(ctx).Where("id = ?", id).First(&rec).Error; err != nil {
		return nil, err
	}
	rec.Version = release.Version
	rec.Name = pkg.Manifest.Metadata.Name
	rec.Runtime = pkg.Manifest.EffectiveRuntimeType()
	rec.Priority = pkg.Manifest.EffectivePriority()
	rec.ContentDigest = release.ContentDigest
	rec.PackagePath = release.PackagePath
	rec.APIVersion = pkg.Manifest.APIVersion
	rec.ManifestJSON = release.ManifestJSON
	rec.ConfigJSON = release.ConfigJSON
	rec.GrantedPermissionsJSON = release.GrantedPermissionsJSON
	rec.ConfigSchemaVersion = pkg.Manifest.ConfigSchemaVersion
	rec.Revision++
	rec.UpdatedAt = time.Now().Unix()
	if err := m.db.WithContext(ctx).Save(&rec).Error; err != nil {
		return nil, err
	}
	if err := m.Reload(ctx); err != nil {
		return nil, err
	}
	return &rec, nil
}

// Uninstall 删除扩展记录并撤销所有界面的授权，保留发布历史、审计、配额和绑定。
func (m *Manager) Uninstall(ctx context.Context, id string) error {
	if err := m.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("id = ?", id).Delete(&model.Extension{}).Error; err != nil {
			return err
		}
		return revokeAllUIGrants(tx, id)
	}); err != nil {
		return err
	}
	return m.Reload(ctx)
}

// ListExtensions 返回已安装扩展列表与当前运行时可用状态。
func (m *Manager) ListExtensions(ctx context.Context) ([]map[string]any, error) {
	var rows []model.Extension
	if err := m.db.WithContext(ctx).Order("priority ASC, id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	snap := m.Snapshot()
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		available := false
		unavailableReason := ""
		if snap != nil {
			if ae, ok := snap.Extensions[row.ID]; ok {
				available = ae.Available
				unavailableReason = ae.UnavailableReason
			}
		}
		out = append(out, map[string]any{
			"extension":          row,
			"available":          available,
			"unavailable_reason": unavailableReason,
		})
	}
	return out, nil
}

// GetExtension 返回单个扩展详情及历史发布记录。
func (m *Manager) GetExtension(ctx context.Context, id string) (map[string]any, error) {
	var row model.Extension
	if err := m.db.WithContext(ctx).Where("id = ?", id).First(&row).Error; err != nil {
		return nil, err
	}
	var releases []model.ExtensionRelease
	_ = m.db.WithContext(ctx).Where("extension_id = ?", id).Order("revision DESC").Find(&releases).Error
	var bindings []model.ExtensionBinding
	_ = m.db.WithContext(ctx).Where("extension_id = ?", id).Order("id ASC").Find(&bindings).Error
	snap := m.Snapshot()
	available := false
	unavailableReason := ""
	if snap != nil {
		if ae, ok := snap.Extensions[id]; ok {
			available = ae.Available
			unavailableReason = ae.UnavailableReason
		}
	}
	return map[string]any{
		"extension":          row,
		"available":          available,
		"unavailable_reason": unavailableReason,
		"releases":           releases,
		"bindings":           bindings,
	}, nil
}

// CreateBinding 创建宿主级扩展绑定并原子重载。
func (m *Manager) CreateBinding(ctx context.Context, b *model.ExtensionBinding) (*model.ExtensionBinding, error) {
	if err := validateBindingRecord(b); err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	b.ID = 0
	b.Revision = 1
	b.CreatedAt = now
	b.UpdatedAt = now
	if err := m.db.WithContext(ctx).Create(b).Error; err != nil {
		return nil, err
	}
	if err := m.Reload(ctx); err != nil {
		return nil, err
	}
	return b, nil
}

// UpdateBinding 更新绑定并递增修订号。
func (m *Manager) UpdateBinding(ctx context.Context, id int64, patch *model.ExtensionBinding) (*model.ExtensionBinding, error) {
	var existing model.ExtensionBinding
	if err := m.db.WithContext(ctx).Where("id = ?", id).First(&existing).Error; err != nil {
		return nil, err
	}
	if patch.ExtensionID != "" {
		existing.ExtensionID = patch.ExtensionID
	}
	if patch.ScopeType != "" {
		existing.ScopeType = patch.ScopeType
	}
	if patch.ScopeID != "" {
		existing.ScopeID = patch.ScopeID
	}
	existing.MatchJSON = patch.MatchJSON
	existing.Enabled = patch.Enabled
	existing.Required = patch.Required
	if patch.Mode != "" {
		existing.Mode = patch.Mode
	}
	if patch.OnMismatch != "" {
		existing.OnMismatch = patch.OnMismatch
	}
	existing.ConfigOverrideJSON = patch.ConfigOverrideJSON
	existing.QuotaJSON = patch.QuotaJSON
	if err := validateBindingRecord(&existing); err != nil {
		return nil, err
	}
	existing.Revision++
	existing.UpdatedAt = time.Now().Unix()
	if err := m.db.WithContext(ctx).Save(&existing).Error; err != nil {
		return nil, err
	}
	if err := m.Reload(ctx); err != nil {
		return nil, err
	}
	return &existing, nil
}

// DeleteBinding 删除绑定并原子重载。
func (m *Manager) DeleteBinding(ctx context.Context, id int64) error {
	if err := m.db.WithContext(ctx).Where("id = ?", id).Delete(&model.ExtensionBinding{}).Error; err != nil {
		return err
	}
	return m.Reload(ctx)
}

// ListBindings 查询绑定列表。
func (m *Manager) ListBindings(ctx context.Context, extID string) ([]model.ExtensionBinding, error) {
	q := m.db.WithContext(ctx).Model(&model.ExtensionBinding{})
	if extID != "" {
		q = q.Where("extension_id = ?", extID)
	}
	var rows []model.ExtensionBinding
	if err := q.Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func validateBindingRecord(b *model.ExtensionBinding) error {
	if b == nil {
		return errors.New("nil binding")
	}
	if strings.TrimSpace(b.ExtensionID) == "" {
		return errors.New("extension_id is required")
	}
	if b.ScopeType == "" {
		b.ScopeType = "global"
	}
	if b.Mode == "" {
		b.Mode = "enforce"
	}
	if b.Mode != "enforce" && b.Mode != "observe" {
		return fmt.Errorf("invalid binding mode %q", b.Mode)
	}
	if b.OnMismatch == "" {
		b.OnMismatch = "skip_candidate"
	}
	if b.OnMismatch != "skip_candidate" && b.OnMismatch != "reject_request" {
		return fmt.Errorf("invalid binding on_mismatch %q", b.OnMismatch)
	}
	if _, err := parseBindingMatch(*b); err != nil {
		return err
	}
	if b.ConfigOverrideJSON != "" {
		var tmp map[string]any
		if err := json.Unmarshal([]byte(b.ConfigOverrideJSON), &tmp); err != nil {
			return fmt.Errorf("invalid config_override_json: %w", err)
		}
	}
	if b.QuotaJSON != "" {
		var q QuotaConfig
		if err := json.Unmarshal([]byte(b.QuotaJSON), &q); err != nil {
			return fmt.Errorf("invalid quota_json: %w", err)
		}
		if err := q.Validate(); err != nil {
			return err
		}
		norm, _ := json.Marshal(q)
		b.QuotaJSON = string(norm)
	}
	return nil
}
