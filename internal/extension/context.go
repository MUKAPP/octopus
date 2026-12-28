package extension

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/bestruirui/octopus/internal/extension/conversation"
)

const MaxProjectedContextBytes = 6 << 20

// RouteInfo 描述当前候选路由与尝试的脱敏元信息（不含渠道 Key 明文）。
type RouteInfo struct {
	Audit          *AuditCorrelation `json:"-"`
	GroupID        int               `json:"groupId"`
	GroupName      string            `json:"groupName"`
	CandidateIndex int               `json:"candidateIndex"`
	CandidateCount int               `json:"candidateCount"`
	ChannelID      int               `json:"channelId"`
	ChannelName    string            `json:"channelName"`
	ModelName      string            `json:"modelName"`
	KeyID          int               `json:"keyId"`
	KeyRemark      string            `json:"keyRemark"`
	AttemptNumber  int               `json:"attemptNumber"`
}

// CandidateSummary 用于 beforeRoute 展示的受限候选列表项。
type CandidateSummary struct {
	ChannelID      int     `json:"channelId"`
	ModelName      string  `json:"modelName"`
	Priority       int     `json:"priority"`
	Weight         int     `json:"weight"`
	RateMultiplier float64 `json:"rateMultiplier"`
}

// AttemptSummary 用于 onAttemptFinished / onRequestFinished 通知的只读结果摘要。
type AttemptSummary struct {
	Status             string `json:"status"`
	UpstreamStatusCode int    `json:"upstreamStatusCode,omitempty"`
	DurationMS         int64  `json:"durationMs"`
	ErrorCode          string `json:"errorCode,omitempty"`
}

// ErrorSummary 描述 onError 阶段可见的脱敏错误摘要。
type ErrorSummary struct {
	StatusCode        int    `json:"statusCode,omitempty"`
	Message           string `json:"message,omitempty"`
	ErrorType         string `json:"type,omitempty"`
	Retryable         bool   `json:"retryable"`
	ResponseCommitted bool   `json:"responseCommitted"`
}

// TaskTickInfo 描述 onTaskTick 触发时的任务元信息。
type TaskTickInfo struct {
	Name            string `json:"name"`
	ScheduledAt     string `json:"scheduledAt"`
	IntervalSeconds int    `json:"intervalSeconds"`
}

// HookContextInput 承载宿主构造的完整阶段上下文，再由 ProjectContext 按权限严格裁剪。
type HookContextInput struct {
	RequestID              string
	AttemptID              int
	PatchVersion           int64
	PatchTracker           *HookPatchTracker `json:"-"`
	APIKeyID               int
	ClientProtocol         string
	RequestModel           string
	OriginalModel          string
	RequestType            string
	Stream                 bool
	Deadline               time.Time
	SessionIDAvailable     bool
	SessionTrusted         bool
	SessionSource          string
	SessionRef             string
	InboundHeaders         http.Header
	RawInboundBody         []byte
	NormalizedBody         []byte
	OriginalConversation   *conversation.Snapshot
	InboundConversation    *conversation.Snapshot
	NormalizedConversation *conversation.Snapshot
	Route                  *RouteInfo
	Candidates             []CandidateSummary
	OutboundProtocol       string
	OutboundHeaders        http.Header
	OutboundBody           []byte
	OutboundIsJSON         bool
	OutboundConv           *conversation.Snapshot
	ResponseStatusCode     int
	ResponseHeaders        http.Header
	ResponseBody           []byte
	ResponseIsJSON         bool
	StreamEventType        string
	StreamEventData        []byte
	StreamEventIsTerminal  bool
	StreamEventIndex       int
	ErrorInfo              *ErrorSummary
	TaskInfo               *TaskTickInfo
	AttemptResult          *AttemptSummary
	RequestSuccess         *bool
	RequestDurationMS      int64
}

// RedactHeaders 返回过滤敏感头后的只读 Header 副本。
func RedactHeaders(headers http.Header) map[string]string {
	out := make(map[string]string)
	for k, vals := range headers {
		if IsHeaderBlocked(k) || len(vals) == 0 {
			continue
		}
		out[strings.ToLower(k)] = vals[0]
	}
	return out
}

// GetSafeHeader 按权限读取非敏感客户端请求头；敏感头永远拒绝。
func GetSafeHeader(headers http.Header, name string) (string, bool) {
	if headers == nil || strings.TrimSpace(name) == "" {
		return "", false
	}
	if IsHeaderBlocked(name) {
		return "", false
	}
	val := headers.Get(name)
	if val == "" {
		return "", false
	}
	return val, true
}

func decodeBodyForContext(raw []byte) (any, bool, string) {
	if len(raw) == 0 {
		return nil, false, "empty"
	}
	if len(raw) > MaxJSONBytes {
		return nil, false, "size_limit"
	}
	// 脚本视图用 float64 映射为 JS Number；补丁引擎另从原文解码以保留精度。
	dec := json.NewDecoder(bytes.NewReader(raw))
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return nil, false, "invalid_json"
	}
	return doc, true, ""
}

// 入站 Hook 的主视图随解析阶段切换，原始入站统计仍可独立对照。
func (in *HookContextInput) inboundConversation() *conversation.Snapshot {
	if in.NormalizedConversation != nil {
		return in.NormalizedConversation
	}
	return in.InboundConversation
}

// ProjectContext 仅投影已授权权限允许访问的字段，杜绝越权读取正文、头或内部对象。
func ProjectContext(in *HookContextInput, granted PermissionSet, cfg map[string]any) map[string]any {
	ctxMap := map[string]any{
		"requestId":      in.RequestID,
		"apiKeyId":       in.APIKeyID,
		"clientProtocol": in.ClientProtocol,
		"requestModel":   in.RequestModel,
		"requestType":    in.RequestType,
		"stream":         in.Stream,
		"patchContext": map[string]any{
			"requestId":    in.RequestID,
			"attemptId":    in.AttemptID,
			"patchVersion": in.PatchVersion,
		},
	}
	if granted.Has(PermConfigRead) {
		ctxMap["config"] = DeepCopyMap(cfg)
	}
	if in.OriginalModel != "" {
		ctxMap["originalModel"] = in.OriginalModel
	}
	if !in.Deadline.IsZero() {
		ctxMap["deadline"] = in.Deadline.UTC().Format(time.RFC3339Nano)
	}
	if granted.Has(PermSessionRead) {
		ctxMap["session"] = map[string]any{
			"available": in.SessionIDAvailable,
			"trusted":   in.SessionTrusted,
			"source":    in.SessionSource,
			"ref":       in.SessionRef,
		}
	}

	inbound := make(map[string]any)
	if granted.Has(PermRequestReadHeaders) && in.InboundHeaders != nil {
		inbound["headers"] = RedactHeaders(in.InboundHeaders)
	}
	if granted.Has(PermRequestReadRaw) && len(in.RawInboundBody) > 0 {
		if doc, ok, reason := decodeBodyForContext(in.RawInboundBody); ok {
			inbound["rawBody"] = doc
			inbound["rawBodyAvailable"] = true
		} else {
			inbound["rawBodyAvailable"] = false
			inbound["rawBodyUnavailableReason"] = reason
		}
	}
	if granted.Has(PermRequestReadNormalized) && len(in.NormalizedBody) > 0 {
		if doc, ok, reason := decodeBodyForContext(in.NormalizedBody); ok {
			inbound["normalizedRequest"] = doc
			inbound["normalizedAvailable"] = true
		} else {
			inbound["normalizedAvailable"] = false
			inbound["normalizedUnavailableReason"] = reason
		}
	}
	if granted.Has(PermConversationReadInbound) {
		if in.InboundConversation != nil {
			inbound["conversation"] = in.InboundConversation.Analysis().ToMap()
			inbound["rawConversation"] = inbound["conversation"]
			if in.OriginalConversation != nil && in.OriginalConversation != in.InboundConversation {
				inbound["rawConversation"] = in.OriginalConversation.Analysis().ToMap()
			}
		}
		if in.NormalizedConversation != nil {
			inbound["normalizedConversation"] = in.NormalizedConversation.Analysis().ToMap()
			inbound["conversation"] = inbound["normalizedConversation"]
		}
		if in.inboundConversation() == nil {
			inbound["conversation"] = map[string]any{
				"available":         false,
				"unavailableReason": "analyzer_not_available",
				"source":            "inbound",
			}
		}
	}
	if len(inbound) > 0 {
		ctxMap["inbound"] = inbound
	}

	if in.Route != nil {
		ctxMap["route"] = map[string]any{
			"groupId":        in.Route.GroupID,
			"groupName":      in.Route.GroupName,
			"candidateIndex": in.Route.CandidateIndex,
			"candidateCount": in.Route.CandidateCount,
			"channelId":      in.Route.ChannelID,
			"channelName":    in.Route.ChannelName,
			"modelName":      in.Route.ModelName,
			"keyId":          in.Route.KeyID,
			"keyRemark":      in.Route.KeyRemark,
			"attemptNumber":  in.Route.AttemptNumber,
		}
	}
	if len(in.Candidates) > 0 {
		cands := make([]map[string]any, len(in.Candidates))
		for i, c := range in.Candidates {
			cands[i] = map[string]any{
				"channelId":      c.ChannelID,
				"modelName":      c.ModelName,
				"priority":       c.Priority,
				"weight":         c.Weight,
				"rateMultiplier": c.RateMultiplier,
			}
		}
		ctxMap["candidates"] = cands
	}

	if in.OutboundProtocol != "" || len(in.OutboundBody) > 0 || in.OutboundConv != nil {
		outbound := map[string]any{
			"protocol": in.OutboundProtocol,
			"isJson":   in.OutboundIsJSON,
		}
		if granted.Has(PermRequestReadHeaders) && in.OutboundHeaders != nil {
			outbound["headers"] = RedactHeaders(in.OutboundHeaders)
		}
		if granted.Has(PermRequestReadOutbound) && in.OutboundIsJSON && len(in.OutboundBody) > 0 {
			if doc, ok, reason := decodeBodyForContext(in.OutboundBody); ok {
				outbound["body"] = doc
				outbound["bodyAvailable"] = true
			} else {
				outbound["bodyAvailable"] = false
				outbound["bodyUnavailableReason"] = reason
			}
		} else if granted.Has(PermRequestReadOutbound) && !in.OutboundIsJSON {
			outbound["bodyAvailable"] = false
			outbound["bodyUnavailableReason"] = "non_json"
		}
		if granted.Has(PermConversationReadOutbound) {
			if in.OutboundConv != nil {
				outbound["conversation"] = in.OutboundConv.Analysis().ToMap()
			} else {
				outbound["conversation"] = map[string]any{
					"available":         false,
					"unavailableReason": "analyzer_not_available",
					"source":            "outbound",
				}
			}
		}
		ctxMap["outbound"] = outbound
	}

	if in.ResponseStatusCode > 0 || len(in.ResponseBody) > 0 {
		respMap := map[string]any{
			"statusCode": in.ResponseStatusCode,
			"isJson":     in.ResponseIsJSON,
		}
		if granted.Has(PermResponseRead) {
			if in.ResponseHeaders != nil {
				respMap["headers"] = RedactHeaders(in.ResponseHeaders)
			}
			if in.ResponseIsJSON && len(in.ResponseBody) > 0 {
				if doc, ok, reason := decodeBodyForContext(in.ResponseBody); ok {
					respMap["body"] = doc
					respMap["bodyAvailable"] = true
				} else {
					respMap["bodyAvailable"] = false
					respMap["bodyUnavailableReason"] = reason
				}
			} else if !in.ResponseIsJSON {
				respMap["bodyAvailable"] = false
				respMap["bodyUnavailableReason"] = "non_json"
			}
		}
		ctxMap["response"] = respMap
	}

	if in.StreamEventType != "" || len(in.StreamEventData) > 0 {
		evMap := map[string]any{
			"type":       in.StreamEventType,
			"index":      in.StreamEventIndex,
			"isTerminal": in.StreamEventIsTerminal,
		}
		if granted.Has(PermStreamRead) && len(in.StreamEventData) > 0 {
			if doc, ok, reason := decodeBodyForContext(in.StreamEventData); ok {
				evMap["data"] = doc
				evMap["dataAvailable"] = true
			} else {
				evMap["dataAvailable"] = false
				evMap["dataUnavailableReason"] = reason
			}
		}
		ctxMap["streamEvent"] = evMap
	}

	if in.ErrorInfo != nil {
		ctxMap["error"] = map[string]any{
			"statusCode":        in.ErrorInfo.StatusCode,
			"message":           in.ErrorInfo.Message,
			"type":              in.ErrorInfo.ErrorType,
			"retryable":         in.ErrorInfo.Retryable,
			"responseCommitted": in.ErrorInfo.ResponseCommitted,
		}
	}

	if in.TaskInfo != nil {
		ctxMap["task"] = map[string]any{
			"name":            in.TaskInfo.Name,
			"scheduledAt":     in.TaskInfo.ScheduledAt,
			"intervalSeconds": in.TaskInfo.IntervalSeconds,
		}
	}

	if in.AttemptResult != nil {
		ctxMap["attempt"] = map[string]any{
			"status":             in.AttemptResult.Status,
			"upstreamStatusCode": in.AttemptResult.UpstreamStatusCode,
			"durationMs":         in.AttemptResult.DurationMS,
			"errorCode":          in.AttemptResult.ErrorCode,
		}
	}
	if in.RequestSuccess != nil {
		ctxMap["result"] = map[string]any{
			"success":    *in.RequestSuccess,
			"durationMs": in.RequestDurationMS,
		}
	}
	enforceProjectedContextSizeLimit(ctxMap, MaxProjectedContextBytes)
	return ctxMap
}

func enforceProjectedContextSizeLimit(ctxMap map[string]any, maxBytes int) {
	if maxBytes <= 0 || len(ctxMap) == 0 {
		return
	}
	withinLimit := func() bool {
		raw, err := json.Marshal(ctxMap)
		return err == nil && len(raw) <= maxBytes
	}
	if withinLimit() {
		return
	}

	type trimStep struct {
		section   string
		bodyKey   string
		availKey  string
		reasonKey string
	}
	steps := []trimStep{
		{"inbound", "rawBody", "rawBodyAvailable", "rawBodyUnavailableReason"},
		{"inbound", "normalizedRequest", "normalizedAvailable", "normalizedUnavailableReason"},
		{"outbound", "body", "bodyAvailable", "bodyUnavailableReason"},
		{"response", "body", "bodyAvailable", "bodyUnavailableReason"},
		{"streamEvent", "data", "dataAvailable", "dataUnavailableReason"},
	}
	for _, step := range steps {
		sec, ok := ctxMap[step.section].(map[string]any)
		if !ok {
			continue
		}
		if _, hasBody := sec[step.bodyKey]; !hasBody {
			continue
		}
		delete(sec, step.bodyKey)
		sec[step.availKey] = false
		sec[step.reasonKey] = "context_size_limit"
		if withinLimit() {
			return
		}
	}

	// 极端情形下如超大 headers / candidates / config 仍超出预算，按确定性顺序兜底裁剪。
	for _, secKey := range []string{"inbound", "outbound", "response"} {
		if sec, ok := ctxMap[secKey].(map[string]any); ok {
			if _, hasHdr := sec["headers"]; hasHdr {
				delete(sec, "headers")
				if withinLimit() {
					return
				}
			}
		}
	}
	if _, hasCands := ctxMap["candidates"]; hasCands {
		delete(ctxMap, "candidates")
		if withinLimit() {
			return
		}
	}
	if _, hasCfg := ctxMap["config"]; hasCfg {
		delete(ctxMap, "config")
	}
}
