package model

// Extension 描述已安装扩展的活动版本元数据与已授权权限。
type Extension struct {
	ID                     string `json:"id" gorm:"primaryKey;size:128"`
	Name                   string `json:"name" gorm:"size:255;not null"`
	Version                string `json:"version" gorm:"size:64;not null"`
	Runtime                string `json:"runtime" gorm:"size:32;not null"`
	Enabled                bool   `json:"enabled" gorm:"default:false;index"`
	Priority               int    `json:"priority" gorm:"index"`
	PackagePath            string `json:"package_path" gorm:"size:512;not null"`
	ContentDigest          string `json:"content_digest" gorm:"size:64;not null"`
	APIVersion             string `json:"api_version" gorm:"size:64;not null"`
	Revision               int64  `json:"revision" gorm:"default:1;not null"`
	ManifestJSON           string `json:"manifest_json" gorm:"type:text;not null"`
	ConfigJSON             string `json:"config_json" gorm:"type:text;not null"`
	GrantedPermissionsJSON string `json:"granted_permissions_json" gorm:"type:text;not null"`
	ConfigSchemaVersion    string `json:"config_schema_version" gorm:"size:32"`
	InstalledAt            int64  `json:"installed_at"`
	UpdatedAt              int64  `json:"updated_at"`
	// 记录最后一次配置导入的共享修订，后续无关写入不能恢复该次启动触发。
	TaskStartSuppressedRevision int64 `json:"-" gorm:"not null;default:0"`
}

func (Extension) TableName() string { return "extensions" }

// ExtensionRuntimeRevision 串行化跨实例发布，修订与全部运行时元数据一起提交。
type ExtensionRuntimeRevision struct {
	ID       int   `gorm:"primaryKey;autoIncrement:false"`
	Revision int64 `gorm:"not null"`
}

func (ExtensionRuntimeRevision) TableName() string { return "extension_runtime_revision" }

// ExtensionTaskLease 按扩展和任务共享租约及下一次允许执行的时间；不随版本切换重置。
type ExtensionTaskLease struct {
	ExtensionID    string `gorm:"primaryKey;size:128"`
	TaskName       string `gorm:"primaryKey;size:64"`
	OwnerToken     string `gorm:"size:64;not null"`
	LeaseExpiresAt int64  `gorm:"not null"`
	NextRunAt      int64  `gorm:"not null"`
}

func (ExtensionTaskLease) TableName() string { return "extension_task_leases" }

// ExtensionProviderSelection 保存管理员对业务扩展点的选择；空值自动解析，builtin:<point> 强制内置。
type ExtensionProviderSelection struct {
	Point       string `json:"point" gorm:"primaryKey;size:128"`
	ExtensionID string `json:"extension_id" gorm:"size:128;not null"`
	Revision    int64  `json:"revision" gorm:"not null"`
	UpdatedAt   int64  `json:"updated_at"`
}

// ExtensionRelease 保留扩展历史发布修订，用于回滚与审计追踪。
type ExtensionRelease struct {
	ID                     int64  `json:"id" gorm:"primaryKey;autoIncrement"`
	ExtensionID            string `json:"extension_id" gorm:"size:128;not null;uniqueIndex:idx_ext_release_id_ver"`
	Version                string `json:"version" gorm:"size:64;not null;uniqueIndex:idx_ext_release_id_ver"`
	ContentDigest          string `json:"content_digest" gorm:"size:64;not null"`
	PackagePath            string `json:"package_path" gorm:"size:512;not null"`
	ManifestJSON           string `json:"manifest_json" gorm:"type:text;not null"`
	ConfigJSON             string `json:"config_json" gorm:"type:text;not null"`
	GrantedPermissionsJSON string `json:"granted_permissions_json" gorm:"type:text;not null"`
	// Effective* 保存离开版本前的生效状态，安装时配置与权限快照保持不变。
	EffectiveConfigJSON             string `json:"effective_config_json,omitempty" gorm:"type:text"`
	EffectiveGrantedPermissionsJSON string `json:"effective_granted_permissions_json,omitempty" gorm:"type:text"`
	Revision                        int64  `json:"revision" gorm:"not null"`
	CreatedAt                       int64  `json:"created_at"`
}

func (ExtensionRelease) TableName() string { return "extension_releases" }

// ExtensionUIGrant 记录按界面与资源摘要隔离的前端授权（供阶段 D 使用）。
type ExtensionUIGrant struct {
	ID               int64  `json:"id" gorm:"primaryKey;autoIncrement"`
	ExtensionID      string `json:"extension_id" gorm:"size:128;not null;uniqueIndex:idx_ext_ui_grant"`
	Surface          string `json:"surface" gorm:"size:32;not null;uniqueIndex:idx_ext_ui_grant"`
	Version          string `json:"version" gorm:"size:64;not null"`
	AssetDigest      string `json:"asset_digest" gorm:"size:64;not null"`
	SDKMajorVersion  int    `json:"sdk_major_version" gorm:"default:1"`
	TrustMode        string `json:"trust_mode" gorm:"size:32;not null"`
	CapabilitiesJSON string `json:"capabilities_json" gorm:"type:text;not null"`
	Enabled          bool   `json:"enabled" gorm:"default:false"`
	ApprovedBy       string `json:"approved_by" gorm:"size:128"`
	ApprovedAt       int64  `json:"approved_at"`
	RevokedRevision  int64  `json:"revoked_revision"`
	UpdatedAt        int64  `json:"updated_at"`
}

func (ExtensionUIGrant) TableName() string { return "extension_ui_grants" }

// ExtensionBinding 是宿主管理的扩展作用域绑定，与扩展自身清单分离。
type ExtensionBinding struct {
	ID                   int64  `json:"id" gorm:"primaryKey;autoIncrement"`
	ExtensionID          string `json:"extension_id" gorm:"size:128;not null;index:idx_ext_bind_ext"`
	ScopeType            string `json:"scope_type" gorm:"size:32;not null;index:idx_ext_bind_scope"`
	ScopeID              string `json:"scope_id" gorm:"size:128;not null;index:idx_ext_bind_scope"`
	ScopeGeneration      int64  `json:"scope_generation" gorm:"not null;default:0"`
	ScopeGenerationsJSON string `json:"scope_generations_json,omitempty" gorm:"type:text"`
	MatchJSON            string `json:"match_json" gorm:"type:text"`
	Enabled              bool   `json:"enabled" gorm:"index"`
	Required             bool   `json:"required" gorm:"default:false"`
	Mode                 string `json:"mode" gorm:"size:16;not null;default:'enforce'"`
	OnMismatch           string `json:"on_mismatch" gorm:"size:32;not null;default:'skip_candidate'"`
	ConfigOverrideJSON   string `json:"config_override_json" gorm:"type:text"`
	QuotaJSON            string `json:"quota_json" gorm:"type:text"`
	Revision             int64  `json:"revision" gorm:"default:1;not null"`
	CreatedAt            int64  `json:"created_at"`
	UpdatedAt            int64  `json:"updated_at"`
	// Status fields are computed by the management API and are never persisted.
	Status       string `json:"status,omitempty" gorm:"-"`
	StatusReason string `json:"status_reason,omitempty" gorm:"-"`
	Valid        bool   `json:"valid" gorm:"-"`
}

func (ExtensionBinding) TableName() string { return "extension_bindings" }

// ExtensionSessionState 记录按 (extension_id, quota_scope_id, session_ref) 隔离的会话配额计数。
type ExtensionSessionState struct {
	ID             int64  `json:"id" gorm:"primaryKey;autoIncrement"`
	ExtensionID    string `json:"extension_id" gorm:"size:128;not null;uniqueIndex:idx_ext_sess_unique"`
	QuotaScopeID   string `json:"quota_scope_id" gorm:"size:191;not null;uniqueIndex:idx_ext_sess_unique"`
	SessionRef     string `json:"session_ref" gorm:"size:128;not null;uniqueIndex:idx_ext_sess_unique"`
	ChargedCalls   int64  `json:"charged_calls" gorm:"default:0;not null"`
	ReservedCalls  int64  `json:"reserved_calls" gorm:"default:0;not null"`
	CompletedCalls int64  `json:"completed_calls" gorm:"default:0;not null"`
	Status         string `json:"status" gorm:"size:32;not null;default:'active'"`
	CreatedAt      int64  `json:"created_at"`
	UpdatedAt      int64  `json:"updated_at"`
}

func (ExtensionSessionState) TableName() string { return "extension_session_state" }

// ExtensionQuotaReservation 记录单次发送编号对应的配额预留与状态机。
type ExtensionQuotaReservation struct {
	ID             int64  `json:"id" gorm:"primaryKey;autoIncrement"`
	DispatchID     string `json:"dispatch_id" gorm:"size:128;not null;uniqueIndex"`
	ExtensionID    string `json:"extension_id" gorm:"size:128;not null;index:idx_ext_res_scope"`
	QuotaScopeID   string `json:"quota_scope_id" gorm:"size:191;not null;index:idx_ext_res_scope"`
	SessionRef     string `json:"session_ref" gorm:"size:128;not null;index:idx_ext_res_scope"`
	RequestID      int64  `json:"request_id" gorm:"index"`
	ChannelID      int    `json:"channel_id"`
	ChannelKeyID   int    `json:"channel_key_id"`
	Status         string `json:"status" gorm:"size:32;not null;index"`
	LeaseExpiresAt int64  `json:"lease_expires_at" gorm:"index"`
	CreatedAt      int64  `json:"created_at"`
	UpdatedAt      int64  `json:"updated_at"`
}

func (ExtensionQuotaReservation) TableName() string { return "extension_quota_reservations" }

// ExtensionKV 提供按扩展与作用域隔离的私有键值存储。
type ExtensionKV struct {
	ID          int64  `json:"id" gorm:"primaryKey;autoIncrement"`
	ExtensionID string `json:"extension_id" gorm:"size:128;not null;uniqueIndex:idx_ext_kv_key"`
	Scope       string `json:"scope" gorm:"size:128;not null;uniqueIndex:idx_ext_kv_key"`
	Key         string `json:"key" gorm:"column:kv_key;size:191;not null;uniqueIndex:idx_ext_kv_key"`
	ValueJSON   string `json:"value_json" gorm:"type:text;not null"`
	Version     int64  `json:"version" gorm:"default:1;not null"`
	ExpiresAt   *int64 `json:"expires_at,omitempty" gorm:"index"`
	UpdatedAt   int64  `json:"updated_at"`
}

func (ExtensionKV) TableName() string { return "extension_kv" }

// ExtensionAudit 保存脱敏后的结构化扩展决策审计记录。
type ExtensionAudit struct {
	ID                 int64  `json:"id" gorm:"primaryKey;autoIncrement"`
	RequestID          int64  `json:"request_id" gorm:"index"`
	ExtensionID        string `json:"extension_id" gorm:"size:128;not null;index"`
	ExtensionVersion   string `json:"extension_version" gorm:"size:64;not null"`
	ExtensionRevision  int64  `json:"extension_revision"`
	BindingID          int64  `json:"binding_id"`
	BindingRevision    int64  `json:"binding_revision"`
	CandidateID        string `json:"candidate_id" gorm:"size:128;index"`
	CandidateChannelID int    `json:"candidate_channel_id"`
	CandidateKeyID     int    `json:"candidate_key_id"`
	DispatchID         string `json:"dispatch_id" gorm:"size:128;index"`
	Hook               string `json:"hook" gorm:"size:64;not null;index"`
	Mode               string `json:"mode" gorm:"size:16;not null"`
	Decision           string `json:"decision" gorm:"size:32;not null"`
	Reason             string `json:"reason" gorm:"size:128"`
	OriginalModel      string `json:"original_model,omitempty" gorm:"size:255"`
	AlgorithmVersion   string `json:"algorithm_version" gorm:"size:64"`
	FieldsJSON         string `json:"fields_json" gorm:"type:text"`
	DurationMS         int64  `json:"duration_ms"`
	ErrorCode          string `json:"error_code" gorm:"size:128"`
	CreatedAt          int64  `json:"created_at" gorm:"index"`
}

func (ExtensionAudit) TableName() string { return "extension_audit" }

// ExtensionResponseChain 持久化 (api_key_id, response_id) 到会话根的映射，以在重启后保留 previous_response_id 链。
type ExtensionResponseChain struct {
	ID          int64  `json:"id" gorm:"primaryKey;autoIncrement"`
	APIKeyID    int    `json:"api_key_id" gorm:"not null;uniqueIndex:idx_ext_resp_chain_key_resp"`
	ResponseID  string `json:"response_id" gorm:"size:191;not null;uniqueIndex:idx_ext_resp_chain_key_resp"`
	SessionRoot string `json:"session_root" gorm:"size:255;not null"`
	ExpiresAt   int64  `json:"expires_at" gorm:"not null;index"`
	CreatedAt   int64  `json:"created_at" gorm:"not null"`
}

func (ExtensionResponseChain) TableName() string { return "extension_response_chains" }

// RoutingPolicy 保存提案 4.1 节声明式路由策略及其版本与启停状态。
type RoutingPolicy struct {
	ID         string `json:"id" gorm:"primaryKey;size:128"`
	Version    int    `json:"version" gorm:"not null;default:1"`
	Name       string `json:"name,omitempty" gorm:"size:255"`
	Enabled    bool   `json:"enabled" gorm:"default:true;index"`
	Priority   int    `json:"priority" gorm:"default:100;index"`
	PolicyYAML string `json:"policy_yaml,omitempty" gorm:"type:text"`
	PolicyJSON string `json:"policy_json" gorm:"type:text;not null"`
	Revision   int64  `json:"revision" gorm:"default:1;not null"`
	CreatedAt  int64  `json:"created_at"`
	UpdatedAt  int64  `json:"updated_at"`
}

func (RoutingPolicy) TableName() string { return "routing_policies" }
