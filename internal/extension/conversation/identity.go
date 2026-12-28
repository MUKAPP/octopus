package conversation

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/bestruirui/octopus/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	defaultChainMaxEntries = 50000
	defaultChainTTL        = 24 * time.Hour
)

// SessionIdentity 描述按优先级识别出的对话身份（与渠道粘性键完全独立）。
type SessionIdentity struct {
	Available bool   `json:"available"`
	Trusted   bool   `json:"trusted"`
	Source    string `json:"source,omitempty"`
	Ref       string `json:"ref,omitempty"`
	RawKey    string `json:"-"`
}

type chainEntry struct {
	root      string
	expiresAt time.Time
}

// ResponseChainStore 维护 (apiKeyID, responseID) -> sessionRoot 的有界映射（可选持久化），
// 用于把 OpenAI Responses 的 previous_response_id 链还原到同一个对话根。
type ResponseChainStore struct {
	mu         sync.RWMutex
	db         *gorm.DB
	entries    map[string]chainEntry
	maxEntries int
	ttl        time.Duration
	nowFunc    func() time.Time
}

// NewResponseChainStore 构造纯内存响应链映射存储。
func NewResponseChainStore(maxEntries int, ttl time.Duration) *ResponseChainStore {
	return NewPersistentResponseChainStore(nil, maxEntries, ttl)
}

// NewPersistentResponseChainStore 构造支持数据库持久化的响应链映射存储。
func NewPersistentResponseChainStore(db *gorm.DB, maxEntries int, ttl time.Duration) *ResponseChainStore {
	if maxEntries <= 0 {
		maxEntries = defaultChainMaxEntries
	}
	if ttl <= 0 {
		ttl = defaultChainTTL
	}
	return &ResponseChainStore{
		db:         db,
		entries:    make(map[string]chainEntry),
		maxEntries: maxEntries,
		ttl:        ttl,
		nowFunc:    time.Now,
	}
}

func chainKey(apiKeyID int, responseID string) string {
	return fmt.Sprintf("%d:%s", apiKeyID, responseID)
}

// ResolveRoot 根据 previous_response_id 查询已有会话根。
func (s *ResponseChainStore) ResolveRoot(apiKeyID int, previousResponseID string) (string, bool) {
	if s == nil {
		return "", false
	}
	rid := strings.TrimSpace(previousResponseID)
	if rid == "" {
		return "", false
	}
	now := s.nowFunc()
	key := chainKey(apiKeyID, rid)
	s.mu.RLock()
	entry, ok := s.entries[key]
	s.mu.RUnlock()
	if ok {
		if now.Before(entry.expiresAt) {
			return entry.root, true
		}
		s.mu.Lock()
		if cur, exists := s.entries[key]; exists && !now.Before(cur.expiresAt) {
			delete(s.entries, key)
		}
		s.mu.Unlock()
	}
	if s.db == nil {
		return "", false
	}
	var row model.ExtensionResponseChain
	err := s.db.Where("api_key_id = ? AND response_id = ? AND expires_at > ?", apiKeyID, rid, now.Unix()).
		First(&row).Error
	if err != nil || strings.TrimSpace(row.SessionRoot) == "" {
		return "", false
	}
	s.mu.Lock()
	s.entries[key] = chainEntry{
		root:      row.SessionRoot,
		expiresAt: time.Unix(row.ExpiresAt, 0),
	}
	s.mu.Unlock()
	return row.SessionRoot, true
}

// RecordResponse 记录本次响应 ID 到会话根的映射；root 为空时以当前响应 ID 作为新根。
func (s *ResponseChainStore) RecordResponse(apiKeyID int, responseID string, root string) string {
	if s == nil {
		return ""
	}
	rid := strings.TrimSpace(responseID)
	if rid == "" {
		return ""
	}
	effectiveRoot := strings.TrimSpace(root)
	if effectiveRoot == "" {
		effectiveRoot = "resp:" + rid
	}
	now := s.nowFunc()
	expiresAt := now.Add(s.ttl)
	key := chainKey(apiKeyID, rid)

	evicted := false
	s.mu.Lock()
	if len(s.entries) >= s.maxEntries {
		evicted = true
		for k, v := range s.entries {
			if !now.Before(v.expiresAt) {
				delete(s.entries, k)
			}
		}
		if len(s.entries) >= s.maxEntries {
			// 仍满时淘汰一批条目保持内存有界。
			removed := 0
			for k := range s.entries {
				delete(s.entries, k)
				removed++
				if removed >= s.maxEntries/10+1 {
					break
				}
			}
		}
	}
	s.entries[key] = chainEntry{
		root:      effectiveRoot,
		expiresAt: expiresAt,
	}
	s.mu.Unlock()

	if s.db != nil {
		row := model.ExtensionResponseChain{
			APIKeyID:    apiKeyID,
			ResponseID:  rid,
			SessionRoot: effectiveRoot,
			ExpiresAt:   expiresAt.Unix(),
			CreatedAt:   now.Unix(),
		}
		_ = s.db.Clauses(clause.OnConflict{
			Columns: []clause.Column{
				{Name: "api_key_id"},
				{Name: "response_id"},
			},
			DoUpdates: clause.AssignmentColumns([]string{"session_root", "expires_at"}),
		}).Create(&row).Error
		if evicted {
			_ = s.db.Where("expires_at <= ?", now.Unix()).Delete(&model.ExtensionResponseChain{}).Error
		}
	}
	return effectiveRoot
}

func hashIdentityRef(apiKeyID int, rawKey string) string {
	h := sha256.New()
	_, _ = h.Write([]byte("octopus-session-identity-v1\x00"))
	_, _ = fmt.Fprintf(h, "%d\x00", apiKeyID)
	_, _ = h.Write([]byte(rawKey))
	return hex.EncodeToString(h.Sum(nil))
}

func scopedIdentity(apiKeyID int, rawID string, source string, trusted bool) SessionIdentity {
	rawKey := fmt.Sprintf("ak:%d:%s", apiKeyID, rawID)
	return SessionIdentity{
		Available: true,
		Trusted:   trusted,
		Source:    source,
		Ref:       hashIdentityRef(apiKeyID, rawKey),
		RawKey:    rawKey,
	}
}

// ResolveIdentity 按提案第 7.1 节优先级识别会话身份，严格绑定已认证 apiKeyID。
// 降级指纹和未映射的 previous_response_id 会标记 Trusted=false，不能用于绕过硬调用上限。
func ResolveIdentity(apiKeyID int, headers http.Header, rawBody []byte, protocol string, chain *ResponseChainStore) SessionIdentity {
	// 1. 显式 X-Octopus-Session-ID。
	if headers != nil {
		if sid := strings.TrimSpace(headers.Get("X-Octopus-Session-ID")); sid != "" {
			return scopedIdentity(apiKeyID, "octopus:"+sid, "header:x-octopus-session-id", true)
		}
	}

	var doc map[string]any
	if len(rawBody) > 0 {
		if decoded, err := decodeJSONObject(rawBody); err == nil {
			doc = decoded
		}
	}

	// 2. OpenAI Responses 的 previous_response_id 链。
	if prevID := strings.TrimSpace(stringField(doc, "previous_response_id")); prevID != "" {
		if root, ok := chain.ResolveRoot(apiKeyID, prevID); ok {
			return scopedIdentity(apiKeyID, root, "previous_response_id", true)
		}
		return SessionIdentity{
			Available: true,
			Trusted:   false,
			Source:    "previous_response_id_unmapped",
			Ref:       hashIdentityRef(apiKeyID, "unmapped:"+prevID),
		}
	}

	// 3. 稳定客户端 conversation / thread / session ID。
	if headers != nil {
		for _, hdr := range []struct {
			name   string
			source string
		}{
			{"X-Conversation-ID", "header:x-conversation-id"},
			{"X-Thread-ID", "header:x-thread-id"},
			{"X-Session-ID", "header:x-session-id"},
		} {
			if val := strings.TrimSpace(headers.Get(hdr.name)); val != "" {
				return scopedIdentity(apiKeyID, hdr.source+":"+val, hdr.source, true)
			}
		}
	}
	if doc != nil {
		if convStr := strings.TrimSpace(stringField(doc, "conversation")); convStr != "" {
			return scopedIdentity(apiKeyID, "conversation:"+convStr, "conversation_id", true)
		}
		if convObj, ok := doc["conversation"].(map[string]any); ok {
			if id := strings.TrimSpace(stringField(convObj, "id")); id != "" {
				return scopedIdentity(apiKeyID, "conversation:"+id, "conversation_id", true)
			}
		}
		if id := strings.TrimSpace(stringField(doc, "conversation_id")); id != "" {
			return scopedIdentity(apiKeyID, "conversation:"+id, "conversation_id", true)
		}
		if id := strings.TrimSpace(stringField(doc, "thread_id")); id != "" {
			return scopedIdentity(apiKeyID, "thread:"+id, "thread_id", true)
		}
		if meta, ok := doc["metadata"].(map[string]any); ok {
			if id := strings.TrimSpace(stringField(meta, "conversation_id")); id != "" {
				return scopedIdentity(apiKeyID, "meta_conversation:"+id, "metadata.conversation_id", true)
			}
			if id := strings.TrimSpace(stringField(meta, "session_id")); id != "" {
				return scopedIdentity(apiKeyID, "meta_session:"+id, "metadata.session_id", true)
			}
			if id := strings.TrimSpace(stringField(meta, "thread_id")); id != "" {
				return scopedIdentity(apiKeyID, "meta_thread:"+id, "metadata.thread_id", true)
			}
			// 4. 明确协议支持的请求链字段。
			if id := strings.TrimSpace(stringField(meta, "chain_id")); id != "" {
				return scopedIdentity(apiKeyID, "chain:"+id, "protocol_chain", true)
			}
		}
	}

	// 5. 消息历史指纹降级识别（明确标记 Trusted=false，不得用于硬调用上限）。
	if fp := buildHistoryFingerprint(doc, protocol); fp != "" {
		return scopedIdentity(apiKeyID, "fp:"+fp, "fingerprint", false)
	}
	return SessionIdentity{Available: false}
}

func buildHistoryFingerprint(doc map[string]any, protocol string) string {
	if doc == nil {
		return ""
	}
	proto := strings.ToLower(strings.TrimSpace(protocol))
	var seed string
	switch proto {
	case "openai/responses", "openai/responses_compact":
		switch tv := doc["input"].(type) {
		case string:
			seed = tv
		case []any:
			if len(tv) > 0 {
				b, err := json.Marshal(tv[0])
				if err == nil {
					seed = string(b)
				}
			}
		}
	default:
		if msgs, ok := doc["messages"].([]any); ok && len(msgs) > 0 {
			b, err := json.Marshal(msgs[0])
			if err == nil {
				seed = string(b)
			}
		}
	}
	if strings.TrimSpace(seed) == "" {
		return ""
	}
	h := sha256.Sum256([]byte(seed))
	return hex.EncodeToString(h[:16])
}

// ExtractResponseID 从非流响应或流式 SSE 事件中提取响应 ID（如 OpenAI Responses 的 response.id）。
func ExtractResponseID(rawBody []byte, isStreamEvent bool) string {
	if len(rawBody) == 0 {
		return ""
	}
	doc, err := decodeJSONObject(rawBody)
	if err != nil {
		return ""
	}
	if isStreamEvent {
		if respObj, ok := doc["response"].(map[string]any); ok {
			if id := strings.TrimSpace(stringField(respObj, "id")); id != "" {
				return id
			}
		}
	}
	return strings.TrimSpace(stringField(doc, "id"))
}
