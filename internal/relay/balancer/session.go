package balancer

import (
	"fmt"
	"sync"
	"time"
)

// SessionEntry 会话保持条目
type SessionEntry struct {
	ChannelID    int
	ChannelKeyID int
	Timestamp    time.Time
	ttl          time.Duration
}

// 全局会话存储
var globalSession sync.Map // key: string -> value: *SessionEntry

// sessionKey 生成会话键：apiKeyID:requestModel
func sessionKey(apiKeyID int, requestModel string) string {
	return fmt.Sprintf("%d:%s", apiKeyID, requestModel)
}

// GetSticky 按当前分组配置和写入时的有效期中较短者判断，调长配置不复活旧记录。
func GetSticky(apiKeyID int, requestModel string, ttl time.Duration) *SessionEntry {
	if ttl <= 0 {
		return nil
	}
	key := sessionKey(apiKeyID, requestModel)
	v, ok := globalSession.Load(key)
	if !ok {
		return nil
	}
	entry := v.(*SessionEntry)
	if time.Since(entry.Timestamp) >= min(ttl, entry.ttl) {
		globalSession.CompareAndDelete(key, entry)
		return nil
	}
	return entry
}

// SetSticky 只在启用会话保持时写入成功的渠道。
func SetSticky(apiKeyID int, requestModel string, channelID, keyID int, ttl time.Duration) {
	if ttl <= 0 {
		return
	}
	globalSession.Store(sessionKey(apiKeyID, requestModel), &SessionEntry{
		ChannelID:    channelID,
		ChannelKeyID: keyID,
		Timestamp:    time.Now(),
		ttl:          ttl,
	})
}

// CleanupStickySessions 定期回收不再被访问的记录，不删除扫描期间刷新的会话。
func CleanupStickySessions() {
	now := time.Now()
	globalSession.Range(func(key, value any) bool {
		entry := value.(*SessionEntry)
		if now.Sub(entry.Timestamp) >= entry.ttl {
			globalSession.CompareAndDelete(key, entry)
		}
		return true
	})
}
