package extension

import (
	"context"
	"encoding/json"
	"time"

	"github.com/bestruirui/octopus/internal/model"
	"gorm.io/gorm"
)

const maxAuditFieldsJSONBytes = 4096

// AuditFilter 描述扩展审计查询条件。
type AuditFilter struct {
	RequestID   int64
	ExtensionID string
	Hook        string
	Decision    string
	Limit       int
	Offset      int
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
	entry.Reason = sanitizeAuditToken(entry.Reason, 128)
	entry.ErrorCode = sanitizeAuditToken(entry.ErrorCode, 128)
	entry.AlgorithmVersion = sanitizeAuditToken(entry.AlgorithmVersion, 64)
	if len(entry.FieldsJSON) > maxAuditFieldsJSONBytes {
		entry.FieldsJSON = "{}"
	}
	if entry.CreatedAt == 0 {
		entry.CreatedAt = time.Now().Unix()
	}
	return s.db.WithContext(ctx).Create(&entry).Error
}

// EncodeAuditFields 将安全标量 map 编码为有界 JSON 字符串。
func EncodeAuditFields(raw map[string]any) string {
	sanitized := SanitizeAuditFields(raw)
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
