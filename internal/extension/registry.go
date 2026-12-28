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
	Record          model.ExtensionBinding
	Match           BindingMatch
	EffectiveConfig map[string]any
	Quota           *QuotaConfig
	Extension       *ActiveExtension
	Priority        int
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
	ProviderSelections     map[string]model.ExtensionProviderSelection
	Providers              map[string][]*activeProvider
	Policies               []*CompiledRoutingPolicy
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

// NeedsOutboundConversation 判断指定作用域下是否存在获授 conversation.read.outbound 的扩展或启用的声明式路由策略。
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
	for _, p := range s.Policies {
		if p.Enabled && p.Match.Matches(scope) {
			return true
		}
	}
	return false
}

// HasPolicyFor 判断指定作用域是否命中任何启用的声明式路由策略。
func (s *Snapshot) HasPolicyFor(scope BindingScope) bool {
	if s == nil || s.DisableExtensions {
		return false
	}
	for _, p := range s.Policies {
		if p != nil && p.Enabled && p.Match.Matches(scope) {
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
	if !s.DisableExtensions {
		for _, p := range s.Policies {
			if p.Enabled && p.Match.Matches(scope) {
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
	metrics             *MetricsCollector
	events              *eventBus
	patchTracker        *HookPatchTracker
	responseChain       *conversation.ResponseChainStore
	snapshot            atomic.Pointer[Snapshot]
	compileCache        map[string]*CompiledExtension
	scheduler           TaskScheduler
	scheduledTasks      map[string]scheduledTask
	taskGeneration      uint64
	runningTasks        map[string]context.CancelFunc
	stopped             bool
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

// Shutdown 停止由扩展管理器注册的全部动态后台任务与事件总线。
func (m *Manager) Shutdown() {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.stopped = true
	m.clearDynamicTasksLocked()
	for _, cancel := range m.runningTasks {
		cancel()
	}
	m.mu.Unlock()
	m.stopEventBus()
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
	metrics := NewMetricsCollector()
	state := NewStateStore(opts.DB)
	state.setMetrics(metrics)
	m := &Manager{
		dir:                 opts.Dir,
		disableExtensions:   opts.DisableExtensions,
		disableUIExtensions: opts.DisableUIExtensions,
		db:                  opts.DB,
		state:               state,
		audit:               NewAuditStore(opts.DB),
		metrics:             metrics,
		events:              newEventBus(),
		patchTracker:        NewHookPatchTracker(),
		responseChain:       conversation.NewPersistentResponseChainStore(opts.DB, 0, 0),
		compileCache:        make(map[string]*CompiledExtension),
		scheduler:           opts.TaskScheduler,
		scheduledTasks:      make(map[string]scheduledTask),
		runningTasks:        make(map[string]context.CancelFunc),
	}
	if err := opts.DB.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).
		Create(&model.ExtensionRuntimeRevision{ID: 1, Revision: 1}).Error; err != nil {
		return nil, fmt.Errorf("initialize extension runtime revision: %w", err)
	}
	// 只处理已过期记录，避免启动新实例时误判其他实例的在途发送。
	if _, err := m.ReclaimExpiredLeases(ctx); err != nil {
		return nil, fmt.Errorf("recover expired extension quota leases: %w", err)
	}
	if err := m.Reload(ctx); err != nil {
		return nil, err
	}
	m.startEventBus()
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

// ReclaimExpiredLeases 回滚过期的未发送预留，并将过期的已扣额发送标为 unknown（不退款）。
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
	compiled, err := CompileJavaScript(manifest, scanned.entrypointSource(), scanned.ContentDigest)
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
	if m.stopped {
		return errors.New("extension manager is stopped")
	}
	var next *Snapshot
	if err := m.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		next, err = m.buildSnapshot(ctx, tx, "")
		return err
	}); err != nil {
		m.pruneCompileCacheLocked(m.Snapshot())
		return err
	}
	m.publishSnapshotLocked(next)
	return nil
}

// buildSnapshot 先完整构造不可变快照，发布目标的错误阻止提交。
// 其它已不可用扩展保持可见和必要绑定保护，不阻塞无关管理操作。
func (m *Manager) buildSnapshot(ctx context.Context, db *gorm.DB, strictID string, metadataOnly ...bool) (*Snapshot, error) {
	revision, err := lockRuntimeRevision(db.WithContext(ctx))
	if err != nil {
		return nil, err
	}
	var extRows []model.Extension
	if err := db.WithContext(ctx).Find(&extRows).Error; err != nil {
		return nil, fmt.Errorf("load extensions: %w", err)
	}
	var bindRows []model.ExtensionBinding
	if err := db.WithContext(ctx).Find(&bindRows).Error; err != nil {
		return nil, fmt.Errorf("load extension bindings: %w", err)
	}

	next := &Snapshot{
		Revision:            revision.Revision,
		DisableExtensions:   m.disableExtensions,
		DisableUIExtensions: m.disableUIExtensions,
		Extensions:          make(map[string]*ActiveExtension, len(extRows)),
		HookActive:          make(map[Hook]bool),
	}

	for _, rec := range extRows {
		strict := rec.ID == strictID && rec.Enabled && !m.disableExtensions
		ae := &ActiveExtension{Record: rec}
		var manifest Manifest
		if err := json.Unmarshal([]byte(rec.ManifestJSON), &manifest); err != nil {
			if strict {
				return nil, fmt.Errorf("extension %s has invalid manifest: %w", rec.ID, err)
			}
			ae.UnavailableReason = "invalid_manifest_json"
			next.Extensions[rec.ID] = ae
			continue
		}
		ae.Manifest = &manifest

		var perms []Permission
		if rec.GrantedPermissionsJSON != "" {
			if err := json.Unmarshal([]byte(rec.GrantedPermissionsJSON), &perms); err != nil && strict {
				return nil, fmt.Errorf("extension %s has invalid granted permissions: %w", rec.ID, err)
			}
		}
		ae.GrantedPermissions = NewPermissionSet(perms)

		instance, err := configObject(rec.ConfigJSON)
		if err == nil {
			ae.InstanceConfig, err = manifest.effectiveConfig(instance, nil)
		}
		if err != nil {
			if strict {
				return nil, fmt.Errorf("extension %s has invalid instance config: %w", rec.ID, err)
			}
			ae.UnavailableReason = "invalid_instance_config"
			next.Extensions[rec.ID] = ae
			continue
		}

		if rec.Enabled && !m.disableExtensions {
			if manifest.EffectiveRuntimeType() == "javascript" && manifest.Runtime.Entrypoint != "" {
				var compiled *CompiledExtension
				var compileErr error
				if len(metadataOnly) > 0 && metadataOnly[0] {
					// 配置导入只复用已加载代码，不扫描或求值包入口。
					if current := m.Snapshot(); current != nil {
						if previous := current.Extensions[rec.ID]; previous != nil && previous.Record.Version == rec.Version && previous.Record.ContentDigest == rec.ContentDigest {
							compiled = previous.Compiled
						}
					}
					if compiled == nil {
						compileErr = errors.New("package not loaded; configuration import does not execute code")
					}
				} else {
					compiled, compileErr = m.getOrCompileLocked(rec, &manifest)
				}
				if compileErr != nil {
					if strict {
						return nil, fmt.Errorf("extension %s@%s is not compatible: %w", rec.ID, rec.Version, compileErr)
					}
					log.Warnf("extension %s@%s unavailable: %v", rec.ID, rec.Version, compileErr)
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

	channelGens, groupGens, keyGens, err := loadResourceGenerations(ctx, db)
	if err != nil {
		return nil, err
	}

	bindings := make([]*CompiledBinding, 0, len(bindRows))
	for _, b := range bindRows {
		strict := b.ExtensionID == strictID
		if !b.Enabled {
			continue
		}
		cb := &CompiledBinding{Record: b, Extension: next.Extensions[b.ExtensionID], Priority: DefaultPriority}
		if cb.Extension != nil {
			cb.Priority = cb.Extension.Record.Priority
		}
		match, err := parseBindingMatch(b)
		if err != nil {
			if strict {
				return nil, fmt.Errorf("extension binding %d invalid match: %w", b.ID, err)
			}
			log.Warnf("extension binding %d invalid match: %v", b.ID, err)
			continue
		}
		cb.Match = match
		if isStaleBindingGeneration(b, channelGens, groupGens, keyGens) {
			if !b.Required {
				continue
			}
			next.HasAnyActiveOrRequired = true
			if cb.Extension != nil {
				unavailable := *cb.Extension
				unavailable.Available = false
				unavailable.UnavailableReason = "stale_resource_generation"
				cb.Extension = &unavailable
			} else {
				cb.Extension = &ActiveExtension{
					Record:            model.Extension{ID: b.ExtensionID},
					Available:         false,
					UnavailableReason: "stale_resource_generation",
				}
			}
			bindings = append(bindings, cb)
			continue
		}
		if ae := cb.Extension; ae != nil && ae.Available {
			cb.EffectiveConfig, err = ae.Manifest.bindingConfig(ae.InstanceConfig, b.ConfigOverrideJSON)
			if err != nil {
				if strict {
					return nil, fmt.Errorf("extension binding %d invalid config: %w", b.ID, err)
				}
				log.Warnf("extension binding %d invalid config", b.ID)
				unavailable := *ae
				unavailable.Available = false
				unavailable.UnavailableReason = "invalid_binding_config"
				cb.Extension = &unavailable
			}
		}
		if b.QuotaJSON != "" {
			var q QuotaConfig
			if err := json.Unmarshal([]byte(b.QuotaJSON), &q); err == nil && q.Validate() == nil {
				cb.Quota = &q
				next.HasAnyQuotaBinding = true
				if b.Mode == "enforce" {
					next.HasAnyActiveOrRequired = true
				}
			} else if strict {
				return nil, fmt.Errorf("extension binding %d invalid quota config", b.ID)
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
	policies, err := m.loadRoutingPolicies(ctx, db)
	if err != nil {
		return nil, err
	}
	next.Policies = policies
	if len(policies) > 0 && !next.DisableExtensions {
		next.HasAnyActiveOrRequired = true
	}
	if err := m.prepareProviders(ctx, db, next, strictID); err != nil {
		return nil, err
	}
	return next, nil
}

func (m *Manager) publishSnapshotLocked(next *Snapshot, metadataOnly ...bool) {
	previousRevision := next.Revision // 首次启动仍遵循清单的 runOnStart。
	if previous := m.snapshot.Load(); previous != nil {
		previousRevision = previous.Revision
	}
	m.snapshot.Store(next)
	m.pruneCompileCacheLocked(next)
	m.syncDynamicTasksLocked(next, previousRevision, metadataOnly...)
}

// pruneCompileCacheLocked 释放当前快照之外的缓存引用；在途快照继续持有旧编译结果。
func (m *Manager) pruneCompileCacheLocked(snap *Snapshot) {
	keep := make(map[string]struct{})
	if snap != nil {
		for _, ae := range snap.Extensions {
			if ae == nil || ae.Compiled == nil {
				continue
			}
			keep[ae.Record.ID+"@"+ae.Record.Version+"#"+ae.Record.ContentDigest] = struct{}{}
		}
	}
	for key := range m.compileCache {
		if _, ok := keep[key]; !ok {
			delete(m.compileCache, key)
		}
	}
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
	ExpectedRevision   *int64         `json:"expected_revision" binding:"required,gte=0"`
	ID                 string         `json:"id"`
	Version            string         `json:"version"`
	ExpectedDigest     string         `json:"expected_digest,omitempty"`
	GrantedPermissions []Permission   `json:"granted_permissions"`
	Config             map[string]any `json:"config,omitempty"`
	Enable             bool           `json:"enable"`
	TrialRuns          []DryRunInput  `json:"trial_runs,omitempty"`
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

	mergedCfg, err := pkg.Manifest.effectiveConfig(in.Config, nil)
	if err != nil {
		return nil, err
	}
	cfgJSONBytes, err := json.Marshal(mergedCfg)
	if err != nil {
		return nil, err
	}
	permJSONBytes, err := json.Marshal(grantedSet.Slice())
	if err != nil {
		return nil, err
	}

	// 进程内省略修订只允许首次安装，不能覆盖已有实例。
	var expected int64
	if in.ExpectedRevision != nil {
		expected = *in.ExpectedRevision
	}
	now := time.Now().Unix()
	var saved model.Extension
	err = m.writeAndPublish(ctx, pkg.ID, func(tx *gorm.DB) error {
		existing, findErr := lockInstance(tx, pkg.ID)
		if findErr != nil && !errors.Is(findErr, gorm.ErrRecordNotFound) {
			return findErr
		}
		if existing.Revision != expected {
			return ErrRevisionConflict
		}
		if findErr == nil && existing.Version != pkg.Version {
			if err := preserveReleaseState(tx, existing); err != nil {
				return err
			}
		}
		if err := validateStateCompatibility(tx, existing, pkg.Manifest); err != nil {
			return err
		}
		if err := m.prepareRelease(ctx, pkg, grantedSet, mergedCfg, in.TrialRuns); err != nil {
			return err
		}
		rev := existing.Revision + 1
		installedAt := existing.InstalledAt
		if findErr != nil {
			installedAt = now
			// 重装不能复用卸载前的修订号；微秒时间戳可由管理端精确表示。
			var releases int64
			if err := tx.Model(&model.ExtensionRelease{}).Where("extension_id = ?", pkg.ID).Count(&releases).Error; err != nil {
				return err
			}
			if releases > 0 {
				rev = time.Now().UnixMicro()
			}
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
		if findErr == nil {
			if err := saveInstance(tx, &saved, expected); err != nil {
				return err
			}
		} else if err := checkedWrite(tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&saved)); err != nil {
			return err
		}
		if err := validateBindings(tx, pkg.ID, pkg.Manifest, mergedCfg); err != nil {
			return err
		}
		// 旧版卸载可能遗留授权，重新安装不能恢复这些授权。
		if errors.Is(findErr, gorm.ErrRecordNotFound) {
			if err := revokeAllUIGrants(tx, &saved); err != nil {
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
			DoNothing: true,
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
		return recordPermissionChanges(tx, existing, &saved)
	})
	if err != nil {
		return nil, err
	}
	return &saved, nil
}

// ErrRevisionConflict 表示调用方看到的记录已不是当前修订。
var ErrRevisionConflict = errors.New("extension revision conflict")

func checkedWrite(result *gorm.DB) error {
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrRevisionConflict
	}
	return nil
}

// 管理 API 显式传入修订；已有进程内调用以调用开始时的快照为准。
func (m *Manager) expectedRevision(id string, expected []int64) int64 {
	if len(expected) == 1 {
		return expected[0]
	}
	if len(expected) == 0 {
		if ae := m.Snapshot().Extensions[id]; ae != nil {
			return ae.Record.Revision
		}
	}
	return 0
}

// 实例写入和绑定校验先锁定同一实例，避免两边分别按旧配置验证后同时提交。
func lockInstance(tx *gorm.DB, id string) (*model.Extension, error) {
	var rec model.Extension
	err := tx.Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).Where("id = ?", id).Take(&rec).Error
	return &rec, err
}

func validateBindings(tx *gorm.DB, id string, manifest *Manifest, instance map[string]any) error {
	var bindings []model.ExtensionBinding
	if err := tx.Select("id", "config_override_json").Where("extension_id = ?", id).Find(&bindings).Error; err != nil {
		return err
	}
	for _, b := range bindings {
		if b.ConfigOverrideJSON != "" {
			if _, err := manifest.bindingConfig(instance, b.ConfigOverrideJSON); err != nil {
				return fmt.Errorf("binding %d: %w", b.ID, err)
			}
		}
	}
	return nil
}

func saveInstance(tx *gorm.DB, rec *model.Extension, expected int64) error {
	return checkedWrite(tx.Model(&model.Extension{}).Where("id = ? AND revision = ?", rec.ID, expected).
		Select("*").Omit("id").Updates(rec))
}

func (m *Manager) updateInstance(ctx context.Context, id string, expected int64, apply func(*gorm.DB, *model.Extension) error, skipRuntimeCheck ...bool) (*model.Extension, error) {
	var saved *model.Extension
	strictID := id
	if len(skipRuntimeCheck) > 0 && skipRuntimeCheck[0] {
		strictID = ""
	}
	err := m.writeAndPublish(ctx, strictID, func(tx *gorm.DB) error {
		rec, err := lockInstance(tx, id)
		if err != nil {
			return err
		}
		if expected <= 0 || rec.Revision != expected {
			return ErrRevisionConflict
		}
		previous := *rec
		if err := apply(tx, rec); err != nil {
			return err
		}
		rec.Revision++
		rec.UpdatedAt = time.Now().Unix()
		saved = rec
		if err := recordPermissionChanges(tx, &previous, rec); err != nil {
			return err
		}
		return saveInstance(tx, rec, expected)
	})
	if err != nil {
		return nil, err
	}
	return saved, nil
}

// SetEnabled 启用或停用指定扩展并原子重载快照。
func (m *Manager) SetEnabled(ctx context.Context, id string, enabled bool, expected ...int64) (*model.Extension, error) {
	return m.updateInstance(ctx, id, m.expectedRevision(id, expected), func(tx *gorm.DB, rec *model.Extension) error {
		rec.Enabled = enabled
		rec.TaskStartSuppressedRevision = 0
		if enabled {
			return validateInstance(tx, rec)
		}
		return nil
	})
}

func validateInstance(tx *gorm.DB, rec *model.Extension) error {
	var manifest Manifest
	if err := json.Unmarshal([]byte(rec.ManifestJSON), &manifest); err != nil {
		return err
	}
	cfg, err := configObject(rec.ConfigJSON)
	if err != nil {
		return err
	}
	merged, err := manifest.effectiveConfig(cfg, nil)
	if err != nil {
		return err
	}
	return validateBindings(tx, rec.ID, &manifest, merged)
}

// UpdateConfig 校验并更新扩展实例配置。
func (m *Manager) UpdateConfig(ctx context.Context, id string, cfg map[string]any, expected ...int64) (*model.Extension, error) {
	return m.updateInstance(ctx, id, m.expectedRevision(id, expected), func(tx *gorm.DB, rec *model.Extension) error {
		var manifest Manifest
		if err := json.Unmarshal([]byte(rec.ManifestJSON), &manifest); err != nil {
			return err
		}
		merged, err := manifest.effectiveConfig(cfg, nil)
		if err != nil {
			return err
		}
		if err := validateBindings(tx, id, &manifest, merged); err != nil {
			return err
		}
		raw, err := json.Marshal(merged)
		if err != nil {
			return err
		}
		rec.ConfigJSON = string(raw)
		rec.TaskStartSuppressedRevision = 0
		return nil
	})
}

// UpdatePermissions 显式更新已授予的后端权限（须为 Manifest 申请集合的子集）。
func (m *Manager) UpdatePermissions(ctx context.Context, id string, perms []Permission, expected int64) (*model.Extension, error) {
	return m.updateInstance(ctx, id, expected, func(_ *gorm.DB, rec *model.Extension) error {
		var manifest Manifest
		if err := json.Unmarshal([]byte(rec.ManifestJSON), &manifest); err != nil {
			return err
		}
		requested := NewPermissionSet(manifest.Permissions)
		granted := NewPermissionSet(perms)
		for p := range granted {
			if err := ValidatePermission(p); err != nil {
				return err
			}
			if !requested.Has(p) {
				return fmt.Errorf("permission %q was not requested by manifest", p)
			}
		}
		raw, err := json.Marshal(granted.Slice())
		if err != nil {
			return err
		}
		rec.GrantedPermissionsJSON = string(raw)
		rec.TaskStartSuppressedRevision = 0
		return nil
	})
}

// Rollback 将扩展活动指针回滚到指定历史发布版本（保留已消耗额度）。
func (m *Manager) Rollback(ctx context.Context, id, targetVersion string, expected int64) (*model.Extension, error) {
	pkg, err := ScanPackageDir(m.dir, id, targetVersion)
	if err != nil {
		return nil, err
	}
	return m.updateInstance(ctx, id, expected, func(tx *gorm.DB, rec *model.Extension) error {
		var release model.ExtensionRelease
		if err := tx.Where("extension_id = ? AND version = ?", id, targetVersion).First(&release).Error; err != nil {
			return err
		}
		if pkg.ContentDigest != release.ContentDigest {
			return fmt.Errorf("rollback package digest mismatch for %s@%s", id, targetVersion)
		}
		// 回滚当前版本只核对摘要，不恢复安装时配置或授权。
		if rec.Version == targetVersion {
			return nil
		}
		if err := preserveReleaseState(tx, rec); err != nil {
			return err
		}
		if err := validateStateCompatibility(tx, rec, pkg.Manifest); err != nil {
			return err
		}
		cfgJSON := release.EffectiveConfigJSON
		if cfgJSON == "" {
			cfgJSON = release.ConfigJSON
		}
		cfg, err := configObject(cfgJSON)
		if err != nil {
			return err
		}
		cfg, err = pkg.Manifest.effectiveConfig(cfg, nil)
		if err != nil {
			return err
		}
		// 版本回滚不能扩权，撤销过的权限必须另行显式授权。
		var current []Permission
		if err := json.Unmarshal([]byte(rec.GrantedPermissionsJSON), &current); err != nil {
			return err
		}
		requested := NewPermissionSet(pkg.Manifest.Permissions)
		granted := NewPermissionSet(nil)
		for _, p := range current {
			if requested.Has(p) {
				granted[p] = struct{}{}
			}
		}
		if err := m.prepareRelease(ctx, pkg, granted, cfg, nil); err != nil {
			return err
		}
		permsJSON, err := json.Marshal(granted.Slice())
		if err != nil {
			return err
		}
		rec.Version = release.Version
		rec.TaskStartSuppressedRevision = 0
		rec.Name = pkg.Manifest.Metadata.Name
		rec.Runtime = pkg.Manifest.EffectiveRuntimeType()
		rec.Priority = pkg.Manifest.EffectivePriority()
		rec.ContentDigest = release.ContentDigest
		rec.PackagePath = release.PackagePath
		rec.APIVersion = pkg.Manifest.APIVersion
		rec.ManifestJSON = release.ManifestJSON
		rec.ConfigJSON = cfgJSON
		rec.GrantedPermissionsJSON = string(permsJSON)
		rec.ConfigSchemaVersion = pkg.Manifest.ConfigSchemaVersion
		return validateInstance(tx, rec)
	})
}

// Uninstall 删除扩展记录并撤销所有界面的授权，保留发布历史、审计、配额和绑定。
func (m *Manager) Uninstall(ctx context.Context, id string, expected int64) error {
	return m.writeAndPublish(ctx, "", func(tx *gorm.DB) error {
		rec, err := lockInstance(tx, id)
		if err != nil {
			return err
		}
		if rec.Revision != expected {
			return ErrRevisionConflict
		}
		if err := preserveReleaseState(tx, rec); err != nil {
			return err
		}
		if err := checkedWrite(tx.Where("id = ? AND revision = ?", id, expected).Delete(&model.Extension{})); err != nil {
			return err
		}
		revoked := *rec
		revoked.Revision++
		revoked.GrantedPermissionsJSON = "[]"
		if err := recordPermissionChanges(tx, rec, &revoked); err != nil {
			return err
		}
		return revokeAllUIGrants(tx, &revoked)
	})
}

func (m *Manager) resolveUIAssetDigest(ctx context.Context, row model.Extension) (string, bool) {
	hasUI := false
	var manifest Manifest
	if json.Unmarshal([]byte(row.ManifestJSON), &manifest) == nil && len(manifest.UI) > 0 {
		hasUI = true
	}
	if m.dir != "" {
		if pkg, err := ScanPackageDir(m.dir, row.ID, row.Version); err == nil {
			if pkg.HasUI {
				return effectiveUIAssetDigest(pkg), true
			}
			return "", hasUI
		}
	}
	var grant model.ExtensionUIGrant
	if err := m.db.WithContext(ctx).Where("extension_id = ? AND asset_digest <> ''", row.ID).
		Order("updated_at DESC, id DESC").First(&grant).Error; err == nil {
		return grant.AssetDigest, true
	}
	return "", hasUI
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
		item := map[string]any{
			"extension":          row,
			"available":          available,
			"unavailable_reason": unavailableReason,
		}
		if digest, hasUI := m.resolveUIAssetDigest(ctx, row); hasUI {
			item["ui_asset_digest"] = digest
		}
		out = append(out, item)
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
	detail := map[string]any{
		"extension":          row,
		"available":          available,
		"unavailable_reason": unavailableReason,
		"releases":           releases,
		"bindings":           bindings,
	}
	if digest, hasUI := m.resolveUIAssetDigest(ctx, row); hasUI {
		detail["ui_asset_digest"] = digest
	}
	return detail, nil
}

func validateBindingConfig(tx *gorm.DB, b *model.ExtensionBinding, expected *int64) error {
	rec, err := lockInstance(tx, b.ExtensionID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if expected != nil && *expected != 0 {
			return ErrRevisionConflict
		}
		// 缺包绑定仍须保留，恢复包后再按 Schema 校验；此时只校验 JSON 对象。
		_, configErr := configObject(b.ConfigOverrideJSON)
		return configErr
	}
	if err != nil {
		return err
	}
	if expected != nil && rec.Revision != *expected {
		return ErrRevisionConflict
	}
	var manifest Manifest
	if err := json.Unmarshal([]byte(rec.ManifestJSON), &manifest); err != nil {
		return err
	}
	instance, err := configObject(rec.ConfigJSON)
	if err != nil {
		return err
	}
	_, err = manifest.bindingConfig(instance, b.ConfigOverrideJSON)
	return err
}

type scopeGenerationsPayload struct {
	Channel map[int]int64 `json:"channel,omitempty"`
	Group   map[int]int64 `json:"group,omitempty"`
	APIKey  map[int]int64 `json:"api_key,omitempty"`
}

func loadResourceGenerations(ctx context.Context, db *gorm.DB) (map[int]int64, map[int]int64, map[int]int64, error) {
	var channels []struct {
		ID         int
		Generation int64
	}
	if err := db.WithContext(ctx).Model(&model.Channel{}).Select("id, generation").Find(&channels).Error; err != nil {
		return nil, nil, nil, err
	}
	var groups []struct {
		ID         int
		Generation int64
	}
	if err := db.WithContext(ctx).Model(&model.Group{}).Select("id, generation").Find(&groups).Error; err != nil {
		return nil, nil, nil, err
	}
	var keys []struct {
		ID         int
		Generation int64
	}
	if err := db.WithContext(ctx).Model(&model.APIKey{}).Select("id, generation").Find(&keys).Error; err != nil {
		return nil, nil, nil, err
	}
	channelGens := make(map[int]int64, len(channels))
	for _, c := range channels {
		channelGens[c.ID] = c.Generation
	}
	groupGens := make(map[int]int64, len(groups))
	for _, g := range groups {
		groupGens[g.ID] = g.Generation
	}
	keyGens := make(map[int]int64, len(keys))
	for _, k := range keys {
		keyGens[k.ID] = k.Generation
	}
	return channelGens, groupGens, keyGens, nil
}

func populateBindingGenerations(tx *gorm.DB, b *model.ExtensionBinding, match BindingMatch) error {
	b.ScopeGeneration = 0
	b.ScopeGenerationsJSON = ""
	switch {
	case b.ScopeType == "channel" && len(match.ChannelIDs) == 1 && len(match.GroupIDs) == 0 && len(match.APIKeyIDs) == 0:
		var ch model.Channel
		err := tx.Select("generation").Where("id = ?", match.ChannelIDs[0]).Take(&ch).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err == nil && ch.Generation > 0 {
			b.ScopeGeneration = ch.Generation
		}
		return nil
	case b.ScopeType == "group" && len(match.GroupIDs) == 1 && len(match.ChannelIDs) == 0 && len(match.APIKeyIDs) == 0:
		var g model.Group
		err := tx.Select("generation").Where("id = ?", match.GroupIDs[0]).Take(&g).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err == nil && g.Generation > 0 {
			b.ScopeGeneration = g.Generation
		}
		return nil
	case b.ScopeType == "api_key" && len(match.APIKeyIDs) == 1 && len(match.ChannelIDs) == 0 && len(match.GroupIDs) == 0:
		var k model.APIKey
		err := tx.Select("generation").Where("id = ?", match.APIKeyIDs[0]).Take(&k).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err == nil && k.Generation > 0 {
			b.ScopeGeneration = k.Generation
		}
		return nil
	}

	var payload scopeGenerationsPayload
	if len(match.ChannelIDs) > 0 {
		var rows []struct {
			ID         int
			Generation int64
		}
		if err := tx.Model(&model.Channel{}).Select("id, generation").Where("id IN ?", match.ChannelIDs).Find(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			if r.Generation > 0 {
				if payload.Channel == nil {
					payload.Channel = make(map[int]int64)
				}
				payload.Channel[r.ID] = r.Generation
			}
		}
	}
	if len(match.GroupIDs) > 0 {
		var rows []struct {
			ID         int
			Generation int64
		}
		if err := tx.Model(&model.Group{}).Select("id, generation").Where("id IN ?", match.GroupIDs).Find(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			if r.Generation > 0 {
				if payload.Group == nil {
					payload.Group = make(map[int]int64)
				}
				payload.Group[r.ID] = r.Generation
			}
		}
	}
	if len(match.APIKeyIDs) > 0 {
		var rows []struct {
			ID         int
			Generation int64
		}
		if err := tx.Model(&model.APIKey{}).Select("id, generation").Where("id IN ?", match.APIKeyIDs).Find(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			if r.Generation > 0 {
				if payload.APIKey == nil {
					payload.APIKey = make(map[int]int64)
				}
				payload.APIKey[r.ID] = r.Generation
			}
		}
	}
	if len(payload.Channel) > 0 || len(payload.Group) > 0 || len(payload.APIKey) > 0 {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		b.ScopeGenerationsJSON = string(raw)
	}
	return nil
}

func isStaleBindingGeneration(b model.ExtensionBinding, channelGens, groupGens, keyGens map[int]int64) bool {
	if b.ScopeGeneration > 0 {
		switch b.ScopeType {
		case "channel":
			id, err := strconv.Atoi(b.ScopeID)
			if err != nil || channelGens[id] != b.ScopeGeneration {
				return true
			}
		case "group":
			id, err := strconv.Atoi(b.ScopeID)
			if err != nil || groupGens[id] != b.ScopeGeneration {
				return true
			}
		case "api_key":
			id, err := strconv.Atoi(b.ScopeID)
			if err != nil || keyGens[id] != b.ScopeGeneration {
				return true
			}
		}
	}
	if b.ScopeGenerationsJSON != "" {
		var payload scopeGenerationsPayload
		if err := json.Unmarshal([]byte(b.ScopeGenerationsJSON), &payload); err == nil {
			for id, locked := range payload.Channel {
				if locked > 0 && channelGens[id] != locked {
					return true
				}
			}
			for id, locked := range payload.Group {
				if locked > 0 && groupGens[id] != locked {
					return true
				}
			}
			for id, locked := range payload.APIKey {
				if locked > 0 && keyGens[id] != locked {
					return true
				}
			}
		}
	}
	return false
}

// CreateBinding 在创建时核对所属扩展修订，并校验最终生效配置。
func (m *Manager) CreateBinding(ctx context.Context, b *model.ExtensionBinding, expected ...int64) (*model.ExtensionBinding, error) {
	if err := validateBindingRecord(b); err != nil {
		return nil, err
	}
	match, err := parseBindingMatch(*b)
	if err != nil {
		return nil, err
	}
	rev := m.expectedRevision(b.ExtensionID, expected)
	now := time.Now().Unix()
	b.ID = 0
	b.Revision = 1
	b.CreatedAt = now
	b.UpdatedAt = now
	if err := m.writeAndPublish(ctx, b.ExtensionID, func(tx *gorm.DB) error {
		if err := validateBindingConfig(tx, b, &rev); err != nil {
			return err
		}
		if err := populateBindingGenerations(tx, b, match); err != nil {
			return err
		}
		return tx.Create(b).Error
	}); err != nil {
		return nil, err
	}
	return b, nil
}

// BindingPatch 区分未提供字段与显式清空/false，供管理端部分编辑。
type BindingPatch struct {
	ExtensionID        *string `json:"extension_id"`
	ScopeType          *string `json:"scope_type"`
	ScopeID            *string `json:"scope_id"`
	MatchJSON          *string `json:"match_json"`
	Enabled            *bool   `json:"enabled"`
	Required           *bool   `json:"required"`
	Mode               *string `json:"mode"`
	OnMismatch         *string `json:"on_mismatch"`
	ConfigOverrideJSON *string `json:"config_override_json"`
	QuotaJSON          *string `json:"quota_json"`
}

// UpdateBinding 在事务内合并补丁并核对绑定修订；失效绑定允许单独停用。
func (m *Manager) UpdateBinding(ctx context.Context, id int64, patch *BindingPatch, expected int64) (*model.ExtensionBinding, error) {
	if patch == nil {
		return nil, errors.New("nil binding patch")
	}
	var existing model.ExtensionBinding
	err := m.writeAndPublish(ctx, "", func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).Where("id = ?", id).Take(&existing).Error; err != nil {
			return err
		}
		if expected <= 0 || existing.Revision != expected {
			return ErrRevisionConflict
		}
		before := existing
		if patch.ExtensionID != nil {
			existing.ExtensionID = *patch.ExtensionID
		}
		if patch.ScopeType != nil {
			existing.ScopeType = *patch.ScopeType
		}
		if patch.ScopeID != nil {
			existing.ScopeID = *patch.ScopeID
		}
		if patch.MatchJSON != nil {
			existing.MatchJSON = *patch.MatchJSON
		}
		if patch.Enabled != nil {
			existing.Enabled = *patch.Enabled
		}
		if patch.Required != nil {
			existing.Required = *patch.Required
		}
		if patch.Mode != nil {
			existing.Mode = *patch.Mode
		}
		if patch.OnMismatch != nil {
			existing.OnMismatch = *patch.OnMismatch
		}
		if patch.ConfigOverrideJSON != nil {
			existing.ConfigOverrideJSON = *patch.ConfigOverrideJSON
		}
		if patch.QuotaJSON != nil {
			existing.QuotaJSON = *patch.QuotaJSON
		}
		before.Enabled = existing.Enabled
		if existing.Enabled || before != existing {
			if err := validateBindingRecord(&existing); err != nil {
				return err
			}
			if err := validateBindingConfig(tx, &existing, nil); err != nil {
				return err
			}
		}
		if patch.ScopeType != nil || patch.ScopeID != nil || patch.MatchJSON != nil {
			match, err := parseBindingMatch(existing)
			if err != nil {
				return err
			}
			if err := populateBindingGenerations(tx, &existing, match); err != nil {
				return err
			}
		}
		existing.Revision++
		existing.UpdatedAt = time.Now().Unix()
		return checkedWrite(tx.Model(&model.ExtensionBinding{}).Where("id = ? AND revision = ?", id, expected).Select("*").Omit("id").Updates(&existing))
	})
	if err != nil {
		return nil, err
	}
	return &existing, nil
}

// DeleteBinding 删除绑定并原子重载。
func (m *Manager) DeleteBinding(ctx context.Context, id, expected int64) error {
	return m.writeAndPublish(ctx, "", func(tx *gorm.DB) error {
		return checkedWrite(tx.Where("id = ? AND revision = ?", id, expected).Delete(&model.ExtensionBinding{}))
	})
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
	if err := m.annotateBindings(ctx, rows); err != nil {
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
