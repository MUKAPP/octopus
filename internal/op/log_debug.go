package op

import (
	"encoding/base64"
	"unicode/utf8"

	"github.com/bestruirui/octopus/internal/model"
)

// 原始正文仅存于 record 私有字段，不进入列表、SSE、数据库或统计备份。
type relayLogDebugAttempt struct {
	request         string
	response        []byte
	receivedBytes   int64
	complete        bool
	responseVersion uint64
}

// RelayLogDebugBody 是一次渠道尝试的原始正文按需返回值。
// 非 UTF-8 正文以 base64 返回，避免 JSON 编码替换原始字节。
type RelayLogDebugBody struct {
	Content       string `json:"content"`
	Encoding      string `json:"encoding"`
	Truncated     bool   `json:"truncated"`
	Complete      bool   `json:"complete"`
	CapturedBytes int64  `json:"captured_bytes"`
	StoredBytes   int    `json:"stored_bytes"`
}

// RelayLogStoreDebugRequest 保存最终出站协议及参数覆盖处理后的请求正文。
func RelayLogStoreDebugRequest(id int64, attemptIndex int, body []byte) {
	relayLogStore.Lock()
	defer relayLogStore.Unlock()
	record, ok := relayLogStore.records[id]
	if !ok || !record.overview.DebugEnabled || record.overview.CurrentAttemptIndex != attemptIndex {
		return
	}
	if record.debugBodies == nil {
		record.debugBodies = make(map[int]*relayLogDebugAttempt)
	}
	record.debugBodies[attemptIndex] = &relayLogDebugAttempt{request: string(body)}
}

// RelayLogStoreDebugResponseStart 在每次实际 HTTP 请求开始时重置响应。
// 重定向链只保留最后一次 HTTP 请求的响应，旧响应的晚到读取凭版本被拒绝。
func RelayLogStoreDebugResponseStart(id int64, attemptIndex int) uint64 {
	relayLogStore.Lock()
	defer relayLogStore.Unlock()
	record, ok := relayLogStore.records[id]
	if !ok || !record.overview.DebugEnabled || record.overview.CurrentAttemptIndex != attemptIndex {
		return 0
	}
	attempt := record.debugBodies[attemptIndex]
	if attempt == nil {
		return 0
	}
	attempt.responseVersion++
	attempt.response = nil
	attempt.receivedBytes = 0
	attempt.complete = false
	return attempt.responseVersion
}

// RelayLogStoreDebugResponse 随读取保存原始响应前缀；取消后晚到的读取不能改写已完成尝试。
func RelayLogStoreDebugResponse(id int64, attemptIndex int, version uint64, body []byte, complete bool) {
	relayLogStore.Lock()
	defer relayLogStore.Unlock()
	record, ok := relayLogStore.records[id]
	if !ok || !record.overview.DebugEnabled || record.overview.CurrentAttemptIndex != attemptIndex {
		return
	}
	attempt := record.debugBodies[attemptIndex]
	if attempt == nil || version == 0 || attempt.responseVersion != version {
		return
	}
	attempt.receivedBytes += int64(len(body))
	remaining := model.RelayLogDebugResponseMaxBytes - len(attempt.response)
	if remaining > 0 {
		attempt.response = append(attempt.response, body[:min(len(body), remaining)]...)
	}
	attempt.complete = attempt.complete || complete
}

func RelayLogStoreDebugBody(id int64, attemptIndex int, response bool) (RelayLogDebugBody, bool) {
	relayLogStore.RLock()
	record, ok := relayLogStore.records[id]
	if !ok {
		relayLogStore.RUnlock()
		return RelayLogDebugBody{}, false
	}
	attempt := record.debugBodies[attemptIndex]
	if attempt == nil {
		relayLogStore.RUnlock()
		return RelayLogDebugBody{}, false
	}
	body := RelayLogDebugBody{Content: attempt.request, Encoding: "utf-8", Complete: true,
		CapturedBytes: int64(len(attempt.request)), StoredBytes: len(attempt.request)}
	if response {
		body.Content = string(attempt.response)
		body.Complete = attempt.complete
		body.CapturedBytes = attempt.receivedBytes
		body.StoredBytes = len(attempt.response)
		body.Truncated = attempt.receivedBytes > int64(body.StoredBytes)
	}
	relayLogStore.RUnlock()
	if !utf8.ValidString(body.Content) {
		body.Content = base64.StdEncoding.EncodeToString([]byte(body.Content))
		body.Encoding = "base64"
	}
	return body, true
}
