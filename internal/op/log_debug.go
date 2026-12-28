package op

import (
	"cmp"
	"encoding/base64"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"
	"unsafe"

	"github.com/bestruirui/octopus/internal/extension"
	"github.com/bestruirui/octopus/internal/model"
	"github.com/looplj/axonhub/llm/httpclient"
)

const debugRedactedValue = "[REDACTED]"

// 原始正文与头部仅存于 record 私有字段，不进入列表、SSE、数据库或统计备份。
type relayLogDebugAttempt struct {
	request                  string
	protocol                 string
	isJSON                   bool
	beforeTransform          string
	normalized               string
	requestHeaders           []RelayLogDebugHeader
	requestHeadersBytes      int
	requestHeadersTruncated  bool
	response                 []byte
	responseHeaders          []RelayLogDebugHeader
	responseHeadersBytes     int
	responseHeadersTruncated bool
	receivedBytes            int64
	complete                 bool
	responseVersion          uint64
}

// RelayLogDebugHeader 是脱敏后的单条 HTTP 头记录。
type RelayLogDebugHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// RelayLogDebugBody 是一次渠道尝试的原始正文按需返回值。
// 非 UTF-8 正文以 base64 返回，避免 JSON 编码替换原始字节。
type RelayLogDebugBody struct {
	Content          string                `json:"content"`
	Encoding         string                `json:"encoding"`
	Truncated        bool                  `json:"truncated"`
	Complete         bool                  `json:"complete"`
	CapturedBytes    int64                 `json:"captured_bytes"`
	StoredBytes      int                   `json:"stored_bytes"`
	Headers          []RelayLogDebugHeader `json:"headers,omitempty"`
	HeadersTruncated bool                  `json:"headers_truncated,omitempty"`
}

func isSensitiveDebugHeader(name string) bool {
	name = strings.TrimSpace(name)
	if httpclient.IsSensitiveHeader(name) {
		return true
	}
	lower := strings.ToLower(name)
	switch lower {
	case "authorization",
		"proxy-authorization",
		"cookie",
		"set-cookie",
		"set-cookie2",
		"x-api-key",
		"api-key",
		"apikey",
		"x-goog-api-key",
		"x-auth-token",
		"x-access-token",
		"x-refresh-token",
		"x-id-token",
		"x-session-token",
		"x-csrf-token",
		"x-xsrf-token",
		"x-amz-security-token",
		"x-aws-security-token",
		"ocp-apim-subscription-key",
		"x-subscription-key":
		return true
	}
	for _, needle := range []string{
		"authorization",
		"cookie",
		"secret",
		"password",
		"passwd",
		"credential",
		"api-key",
		"apikey",
		"api_key",
		"private-key",
		"private_key",
		"auth-token",
		"access-token",
		"refresh-token",
		"session-token",
		"security-token",
		"csrf-token",
		"xsrf-token",
		"id-token",
		"bearer",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func sanitizeDebugHeaderValue(name, value string) string {
	if !isSensitiveDebugHeader(name) {
		return value
	}
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "authorization" || lower == "proxy-authorization" {
		if scheme, _, found := strings.Cut(strings.TrimSpace(value), " "); found {
			switch strings.ToLower(scheme) {
			case "bearer", "basic", "digest", "aws4-hmac-sha256":
				return scheme + " " + debugRedactedValue
			}
		}
	}
	return debugRedactedValue
}

func sanitizeDebugHeaders(headers http.Header) ([]RelayLogDebugHeader, int, bool) {
	if len(headers) == 0 {
		return nil, 0, false
	}
	names := make([]string, 0, len(headers))
	for name := range headers {
		names = append(names, name)
	}
	slices.SortFunc(names, func(a, b string) int {
		if c := cmp.Compare(strings.ToLower(a), strings.ToLower(b)); c != 0 {
			return c
		}
		return cmp.Compare(a, b)
	})

	const entryOverhead = int(unsafe.Sizeof(RelayLogDebugHeader{}))
	var out []RelayLogDebugHeader
	totalBytes := 0
	truncated := false
headersLoop:
	for _, name := range names {
		for _, value := range headers[name] {
			sanitized := sanitizeDebugHeaderValue(name, value)
			entryBytes := entryOverhead + len(name) + len(sanitized)
			if totalBytes+entryBytes > model.RelayLogDebugHeadersMaxBytes {
				truncated = true
				break headersLoop
			}
			// 独立复制保存的字符串，避免短值引用更大的原始缓冲。
			out = append(out, RelayLogDebugHeader{Name: strings.Clone(name), Value: strings.Clone(sanitized)})
			totalBytes += entryBytes
		}
	}
	if len(out) == 0 {
		return nil, 0, truncated
	}
	// 只保留精确条目数的容量，使条目数组与已计入的开销一致。
	stored := make([]RelayLogDebugHeader, len(out))
	copy(stored, out)
	return stored, totalBytes, truncated
}

// RelayLogStoreDebugInbound 复用注册时尚未合并渠道参数的标准化正文。
func RelayLogStoreDebugInbound(id int64, raw, beforeParsedPatch []byte, requestType string) {
	relayLogStore.Lock()
	defer relayLogStore.Unlock()
	record := relayLogStore.records[id]
	if record == nil || !record.overview.DebugEnabled {
		return
	}
	record.debugInbound.raw = string(raw)
	record.debugInbound.parsed = string(beforeParsedPatch)
	record.debugInbound.requestType = requestType
	if !record.overview.RequestContentTruncated {
		record.debugInbound.normalized = record.overview.RequestContent
	}
}

// RelayLogStoreReplay 一次读取同一请求和指定尝试，缺失的快照不从其他尝试推断。
func RelayLogStoreReplay(id int64, attemptIndex int) (*extension.RequestReplay, bool) {
	relayLogStore.RLock()
	defer relayLogStore.RUnlock()
	record := relayLogStore.records[id]
	if record == nil {
		return nil, false
	}
	r := extension.RequestReplay{
		ClientProtocol: record.overview.ClientProtocol,
		RequestModel:   record.overview.RequestModelName,
		RequestType:    record.debugInbound.requestType,
		Stream:         record.overview.Stream,
		Raw:            record.debugInbound.raw,
		Parsed:         cmp.Or(record.debugInbound.parsed, record.debugInbound.normalized),
		Normalized:     record.debugInbound.normalized,
	}
	if attempt := record.debugBodies[attemptIndex]; attempt != nil {
		r.Outbound, r.OutboundProtocol = attempt.request, attempt.protocol
		r.OutboundJSON = attempt.isJSON
		r.OutboundHeaders = make(http.Header)
		for _, kv := range attempt.requestHeaders {
			if kv.Name != "" && !extension.IsHeaderBlocked(kv.Name) {
				r.OutboundHeaders.Add(kv.Name, kv.Value)
			}
		}
		r.BeforeTransform = attempt.beforeTransform
		r.CandidateNormalized = cmp.Or(attempt.normalized, r.Normalized)
	}
	return &r, true
}

// RelayLogDebugStages 仅在调试模式下随候选传至实际发送门。
type RelayLogDebugStages struct {
	BeforeTransform, Normalized []byte
	Protocol                    string
	IsJSON                      bool
}

// RelayLogStoreDebugRequest 保存冻结请求及其实际协议，并保留运行时用于候选的标准化视图。
func RelayLogStoreDebugRequest(id int64, attemptIndex int, body []byte, headers http.Header, stages RelayLogDebugStages) {
	sanitized, headerBytes, truncated := sanitizeDebugHeaders(headers)

	relayLogStore.Lock()
	defer relayLogStore.Unlock()
	record, ok := relayLogStore.records[id]
	if !ok || !record.overview.DebugEnabled || record.overview.CurrentAttemptIndex != attemptIndex {
		return
	}
	if record.debugBodies == nil {
		record.debugBodies = make(map[int]*relayLogDebugAttempt)
	}
	record.debugBodies[attemptIndex] = &relayLogDebugAttempt{
		request:                 string(body),
		protocol:                stages.Protocol,
		isJSON:                  stages.IsJSON,
		beforeTransform:         string(stages.BeforeTransform),
		normalized:              string(stages.Normalized),
		requestHeaders:          sanitized,
		requestHeadersBytes:     headerBytes,
		requestHeadersTruncated: truncated,
	}
}

// RelayLogStoreDebugRequestHeaders 在首个 HTTP 传输边界更新脱敏后的请求头。
// 后续重定向保留首跳头部，与该渠道尝试最初构造的请求正文配对。
func RelayLogStoreDebugRequestHeaders(id int64, attemptIndex int, headers http.Header) {
	sanitized, headerBytes, truncated := sanitizeDebugHeaders(headers)

	relayLogStore.Lock()
	defer relayLogStore.Unlock()
	record, ok := relayLogStore.records[id]
	if !ok || !record.overview.DebugEnabled || record.overview.CurrentAttemptIndex != attemptIndex {
		return
	}
	if record.debugBodies == nil {
		record.debugBodies = make(map[int]*relayLogDebugAttempt)
	}
	attempt := record.debugBodies[attemptIndex]
	if attempt == nil {
		attempt = &relayLogDebugAttempt{}
		record.debugBodies[attemptIndex] = attempt
	}
	if attempt.responseVersion != 0 {
		return
	}
	attempt.requestHeaders = sanitized
	attempt.requestHeadersBytes = headerBytes
	attempt.requestHeadersTruncated = truncated
}

// RelayLogStoreDebugResponseStart 在每次实际 HTTP 请求开始时重置响应与响应头。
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
	attempt.responseHeaders = nil
	attempt.responseHeadersBytes = 0
	attempt.responseHeadersTruncated = false
	attempt.receivedBytes = 0
	attempt.complete = false
	return attempt.responseVersion
}

// RelayLogStoreDebugResponseHeaders 保存脱敏后的上游响应头；凭 responseVersion 防止旧重定向响应覆盖。
func RelayLogStoreDebugResponseHeaders(id int64, attemptIndex int, version uint64, headers http.Header) {
	sanitized, headerBytes, truncated := sanitizeDebugHeaders(headers)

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
	attempt.responseHeaders = sanitized
	attempt.responseHeadersBytes = headerBytes
	attempt.responseHeadersTruncated = truncated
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
	body := RelayLogDebugBody{
		Content:          attempt.request,
		Encoding:         "utf-8",
		Complete:         true,
		CapturedBytes:    int64(len(attempt.request)),
		StoredBytes:      len(attempt.request),
		Headers:          slices.Clone(attempt.requestHeaders),
		HeadersTruncated: attempt.requestHeadersTruncated,
	}
	if response {
		body.Content = string(attempt.response)
		body.Complete = attempt.complete
		body.CapturedBytes = attempt.receivedBytes
		body.StoredBytes = len(attempt.response)
		body.Truncated = attempt.receivedBytes > int64(body.StoredBytes)
		body.Headers = slices.Clone(attempt.responseHeaders)
		body.HeadersTruncated = attempt.responseHeadersTruncated
	}
	relayLogStore.RUnlock()
	if !utf8.ValidString(body.Content) {
		body.Content = base64.StdEncoding.EncodeToString([]byte(body.Content))
		body.Encoding = "base64"
	}
	return body, true
}
