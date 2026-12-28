package extension

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/bestruirui/octopus/internal/model"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const maxAuditFieldsJSONBytes = 4096

func isSQLiteDB(db *gorm.DB) bool {
	return db != nil && db.Dialector != nil && db.Dialector.Name() == "sqlite"
}

func isSQLiteBusyErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "database is locked") ||
		strings.Contains(msg, "sqlite_busy") ||
		strings.Contains(msg, "database table is locked")
}

func retrySQLiteBusy(ctx context.Context, sqlite bool, fn func() error) error {
	if !sqlite {
		return fn()
	}
	const maxAttempts = 8
	var err error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		err = fn()
		if err == nil || !isSQLiteBusyErr(err) || ctx.Err() != nil || attempt == maxAttempts-1 {
			return err
		}
		backoff := time.Duration(5*(attempt+1)) * time.Millisecond
		if backoff > 25*time.Millisecond {
			backoff = 25 * time.Millisecond
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return err
		case <-timer.C:
		}
	}
	return err
}

// AuditFilter 描述扩展审计查询条件。
type AuditFilter struct {
	RequestID   int64
	BindingID   int64
	CandidateID string
	DispatchID  string
	ExtensionID string
	Hook        string
	Decision    string
	Limit       int
	Offset      int
}

// AuditCorrelation 只归属一次候选准备；锁同时覆盖记录写入与发送关联，避免取消时漏关联。
type AuditCorrelation struct {
	mu          sync.Mutex
	candidateID string
	dispatchID  string
}

func NewAuditCorrelation() *AuditCorrelation {
	return &AuditCorrelation{candidateID: uuid.NewString()}
}

func (s *AuditStore) recordCandidate(ctx context.Context, entry model.ExtensionAudit, correlation *AuditCorrelation) error {
	if correlation == nil {
		return s.Record(ctx, entry)
	}
	correlation.mu.Lock()
	defer correlation.mu.Unlock()
	entry.CandidateID = correlation.candidateID
	entry.DispatchID = correlation.dispatchID
	return s.Record(ctx, entry)
}

// StartDispatch 在 transport 接管一次逻辑尝试后关联其全部候选决策，不复用配额租约编号。
// 重定向属于同一逻辑尝试；只有宿主选择新候选才创建新的关联对象。
func (s *AuditStore) StartDispatch(ctx context.Context, correlation *AuditCorrelation) error {
	if correlation == nil || s == nil || s.db == nil {
		return nil
	}
	correlation.mu.Lock()
	defer correlation.mu.Unlock()
	if correlation.dispatchID != "" {
		return nil
	}
	correlation.dispatchID = uuid.NewString()
	return retrySQLiteBusy(ctx, isSQLiteDB(s.db), func() error {
		return s.db.WithContext(ctx).Model(&model.ExtensionAudit{}).
			Where("candidate_id = ? AND dispatch_id = ?", correlation.candidateID, "").
			Update("dispatch_id", correlation.dispatchID).Error
	})
}

// AuditStore 管理脱敏扩展决策审计的持久化与查询。
type AuditStore struct {
	db *gorm.DB
}

// NewAuditStore 构造审计存储。
func NewAuditStore(db *gorm.DB) *AuditStore {
	return &AuditStore{db: db}
}

// Record 保存一条经过脱敏和长度裁剪的审计记录。
func (s *AuditStore) Record(ctx context.Context, entry model.ExtensionAudit) error {
	if s == nil || s.db == nil {
		return nil
	}
	entry.Reason = auditReason(entry.Reason)
	entry.ErrorCode = auditError(entry.ErrorCode)
	entry.AlgorithmVersion = sanitizeAuditToken(entry.AlgorithmVersion, 64)
	var fields map[string]any
	if len(entry.FieldsJSON) <= maxAuditFieldsJSONBytes {
		_ = json.Unmarshal([]byte(entry.FieldsJSON), &fields)
	}
	entry.FieldsJSON = EncodeAuditFields(fields)
	if entry.CreatedAt == 0 {
		entry.CreatedAt = time.Now().Unix()
	}
	return retrySQLiteBusy(ctx, isSQLiteDB(s.db), func() error {
		row := entry
		row.ID = 0
		return s.db.WithContext(ctx).Create(&row).Error
	})
}

// EncodeAuditFields 将安全标量 map 编码为有界 JSON 字符串。
func EncodeAuditFields(raw map[string]any) string {
	sanitized := make(map[string]any)
	for key, value := range SanitizeAuditFields(raw) {
		if !auditFieldAllowed(key) {
			continue
		}
		switch v := value.(type) {
		case bool:
			sanitized[key] = v
		case int:
			if math.Abs(float64(v)) <= 1e12 {
				sanitized[key] = v
			}
		case int64:
			if math.Abs(float64(v)) <= 1e12 {
				sanitized[key] = v
			}
		case float64:
			if math.Abs(v) <= 1e12 {
				sanitized[key] = v
			}
		case string:
			if key == "permission" && ValidatePermission(Permission(v)) == nil {
				sanitized[key] = v
			} else if key == "surface" && (v == UISurfaceAdmin || v == UISurfaceAPIKey) {
				sanitized[key] = v
			} else if key == "trust_mode" && (v == UITrustDeclarative || v == UITrustTrustedPage || v == UITrustIsolated) {
				sanitized[key] = v
			} else if (key == "algorithmVersion" || key == "source" || key == "reason") && len(v) <= 64 && reasonCodePattern.MatchString(v) {
				sanitized[key] = v
			}
		}
	}
	if len(sanitized) == 0 {
		return ""
	}
	b, err := json.Marshal(sanitized)
	if err != nil || len(b) > maxAuditFieldsJSONBytes {
		return ""
	}
	return string(b)
}

// List 查询扩展审计记录。
func (s *AuditStore) List(ctx context.Context, filter AuditFilter) ([]model.ExtensionAudit, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := s.db.WithContext(ctx).Model(&model.ExtensionAudit{})
	if filter.RequestID > 0 {
		q = q.Where("request_id = ?", filter.RequestID)
	}
	if filter.BindingID > 0 {
		q = q.Where("binding_id = ?", filter.BindingID)
	}
	if filter.CandidateID != "" {
		q = q.Where("candidate_id = ?", filter.CandidateID)
	}
	if filter.DispatchID != "" {
		q = q.Where("dispatch_id = ?", filter.DispatchID)
	}
	if filter.ExtensionID != "" {
		q = q.Where("extension_id = ?", filter.ExtensionID)
	}
	if filter.Hook != "" {
		q = q.Where("hook = ?", filter.Hook)
	}
	if filter.Decision != "" {
		q = q.Where("decision = ?", filter.Decision)
	}
	var rows []model.ExtensionAudit
	if err := q.Order("id DESC").Offset(max(0, filter.Offset)).Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// CleanupOlderThan 删除指定时间戳之前的历史审计记录。
func (s *AuditStore) CleanupOlderThan(ctx context.Context, cutoffUnix int64) (int64, error) {
	if s == nil || s.db == nil {
		return 0, nil
	}
	res := s.db.WithContext(ctx).Where("created_at < ?", cutoffUnix).Delete(&model.ExtensionAudit{})
	return res.RowsAffected, res.Error
}

func sanitizeAuditToken(raw string, maxLen int) string {
	if raw == "" {
		return ""
	}
	if len(raw) > maxLen {
		raw = raw[:maxLen]
	}
	var b []byte
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == ':' || c == '-' {
			b = append(b, c)
		} else {
			b = append(b, '_')
		}
	}
	return string(b)
}

// 原因与错误码保留符合安全 token 规范（reasonCodePattern）的脱敏码，非安全文本折叠为宿主默认码。
func auditReason(raw string) string {
	if raw == "" {
		return ""
	}
	if reasonCodePattern.MatchString(raw) {
		return raw
	}
	return "extension_decision"
}

func auditError(raw string) string {
	if raw == "" {
		return ""
	}
	if reasonCodePattern.MatchString(raw) {
		return raw
	}
	return "extension_error"
}

func auditFieldAllowed(key string) bool {
	switch key {
	case "permission", "surface", "trust_mode", "grant_id", "grant_revision", "capability_count", "enabled", "valid",
		"count", "v", "actionTurns", "userTurns", "userMessages", "assistantTurns", "assistantActionTurns",
		"assistantSegments", "toolPairs", "matchedToolCalls", "userInputEstimate",
		"reasoningBlocks", "available", "changed", "patch_count",
		"algorithmVersion", "source", "reason",
		"stream_enqueued", "stream_processed", "stream_dropped", "stream_budget_exceeded":
		return true
	default:
		return false
	}
}

func recordAuthorizationAudit(tx *gorm.DB, rec *model.Extension, reason string, fields map[string]any) error {
	return NewAuditStore(tx).Record(tx.Statement.Context, model.ExtensionAudit{
		ExtensionID: rec.ID, ExtensionVersion: rec.Version, ExtensionRevision: rec.Revision,
		Hook: "authorization", Mode: "enforce", Decision: "pass", Reason: reason, FieldsJSON: EncodeAuditFields(fields),
	})
}

func recordPermissionChanges(tx *gorm.DB, before, after *model.Extension) error {
	var previous, current []Permission
	if before.GrantedPermissionsJSON != "" {
		if err := json.Unmarshal([]byte(before.GrantedPermissionsJSON), &previous); err != nil {
			return err
		}
	}
	if err := json.Unmarshal([]byte(after.GrantedPermissionsJSON), &current); err != nil {
		return err
	}
	oldSet, newSet := NewPermissionSet(previous), NewPermissionSet(current)
	for _, change := range []struct {
		set, other PermissionSet
		reason     string
	}{
		{oldSet, newSet, "permission_revoked"}, {newSet, oldSet, "permission_granted"},
	} {
		for _, permission := range change.set.Slice() {
			if !change.other.Has(permission) {
				if err := recordAuthorizationAudit(tx, after, change.reason, map[string]any{"permission": string(permission)}); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
