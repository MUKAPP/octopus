package relay

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/bestruirui/octopus/internal/db"
	"github.com/bestruirui/octopus/internal/extension"
	"github.com/bestruirui/octopus/internal/extension/conversation"
	dbmodel "github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/op"
	"github.com/bestruirui/octopus/internal/relay/balancer"
	"github.com/bestruirui/octopus/internal/utils/log"
	"github.com/gin-gonic/gin"
	"github.com/looplj/axonhub/llm"
	"github.com/looplj/axonhub/llm/httpclient"
	"github.com/looplj/axonhub/llm/pipeline"
	"github.com/looplj/axonhub/llm/pipeline/stream"
	"github.com/looplj/axonhub/llm/transformer"
)

// relayExtensionRejectError 表示扩展策略显式拒绝整个请求，不触发回退或上游重试。
type relayExtensionRejectError struct {
	statusCode int
	errType    string
	message    string
	reason     string
}

func (e *relayExtensionRejectError) Error() string {
	if e.message != "" {
		return e.message
	}
	if e.reason != "" {
		return e.reason
	}
	return "request rejected by extension"
}

func isJSONContentType(contentType string) bool {
	return strings.Contains(strings.ToLower(contentType), "application/json")
}

func cloneLLMRequestShallow(src *llm.Request) *llm.Request {
	if src == nil {
		return nil
	}
	copied := *src
	// EnsureUsage 会原地修改已有选项，不应影响后续候选。
	if src.StreamOptions != nil {
		options := *src.StreamOptions
		copied.StreamOptions = &options
	}
	return &copied
}

// preserveImageRequestBinaryFields restores image bytes that are intentionally
// omitted from the JSON view exposed to extensions. The metadata remains
// patchable, while the original image and mask payloads stay available to the
// outbound transformer.
func preserveImageRequestBinaryFields(dst, src *llm.Request) {
	if dst == nil || src == nil || src.Image == nil {
		return
	}
	if dst.Image == nil {
		image := *src.Image
		dst.Image = &image
	}
	dst.Image.Images = make([][]byte, len(src.Image.Images))
	for i, data := range src.Image.Images {
		dst.Image.Images[i] = append([]byte(nil), data...)
	}
	dst.Image.Mask = append([]byte(nil), src.Image.Mask...)
}

func cloneHTTPRequestForDispatch(src *httpclient.Request) *httpclient.Request {
	if src == nil {
		return nil
	}
	copied := *src
	if src.Headers != nil {
		copied.Headers = src.Headers.Clone()
	}
	if src.Query != nil {
		q := make(map[string][]string, len(src.Query))
		for k, v := range src.Query {
			q[k] = append([]string(nil), v...)
		}
		copied.Query = q
	}
	if src.Body != nil {
		copied.Body = append([]byte(nil), src.Body...)
	}
	return &copied
}

func (r *relayRun) effectiveInboundHeaders() http.Header {
	if r.clientHeaders != nil {
		return r.clientHeaders
	}
	if r.c != nil && r.c.Request != nil {
		return r.c.Request.Header
	}
	return nil
}

func (ra *relayAttempt) recordResponseID(rawBody []byte, isStreamEvent bool) {
	if ra == nil || !ra.hasExtensionWork() {
		return
	}
	ra.modelNamesMu.Lock()
	alreadySet := ra.capturedResponseID != ""
	ra.modelNamesMu.Unlock()
	if alreadySet {
		return
	}
	if id := conversation.ExtractResponseID(rawBody, isStreamEvent); id != "" {
		ra.modelNamesMu.Lock()
		if ra.capturedResponseID == "" {
			ra.capturedResponseID = id
		}
		ra.modelNamesMu.Unlock()
	}
}

func (ra *relayAttempt) commitResponseChain() {
	if ra == nil || !ra.hasExtensionWork() || ra.extManager.ResponseChain() == nil {
		return
	}
	ra.modelNamesMu.Lock()
	rid := ra.capturedResponseID
	ra.modelNamesMu.Unlock()
	if rid == "" {
		return
	}
	apiKeyID := 0
	if ra.metrics != nil {
		apiKeyID = ra.metrics.APIKeyID
	}
	root := ""
	if ra.sessionIdentity.Available && ra.sessionIdentity.Trusted && ra.sessionIdentity.RawKey != "" {
		// 仅保留无 apiKeyID 前缀的 root 字符串，确保与 ResponseChainStore 键格式一致。
		prefix := fmt.Sprintf("ak:%d:", apiKeyID)
		root = strings.TrimPrefix(ra.sessionIdentity.RawKey, prefix)
	}
	ra.extManager.ResponseChain().RecordResponse(apiKeyID, rid, root)
}

const relayInboundExtStateContextKey = "relay_inbound_ext_state"

type inboundExtState struct {
	originalModel string
	patchTracker  *extension.HookPatchTracker
	patchVersion  int64
}

func getOrInitInboundExtState(c *gin.Context, extMgr *extension.Manager, snap *extension.Snapshot) *inboundExtState {
	if c != nil {
		if v, ok := c.Get(relayInboundExtStateContextKey); ok {
			if st, ok := v.(*inboundExtState); ok && st != nil {
				return st
			}
		}
	}
	var tracker *extension.HookPatchTracker
	if extMgr != nil && snap != nil && (snap.HasAnyActiveOrRequired || snap.HasAnyQuotaBinding) {
		tracker = extension.NewHookPatchTracker()
	}
	st := &inboundExtState{
		patchTracker: tracker,
		patchVersion: 1,
	}
	if c != nil {
		c.Set(relayInboundExtStateContextKey, st)
	}
	return st
}

func (r *relayRun) hasExtensionWork() bool {
	return r != nil && r.extManager != nil && r.extSnapshot != nil &&
		(r.extSnapshot.HasAnyActiveOrRequired || r.extSnapshot.HasAnyQuotaBinding)
}

func (r *relayRun) hasObserveQuotaWork(scope extension.BindingScope) bool {
	if r == nil || r.extSnapshot == nil || !r.extSnapshot.HasAnyQuotaBinding {
		return false
	}
	for _, b := range r.extSnapshot.MatchBindings(scope) {
		if b.Quota != nil && b.Record.Mode == "observe" {
			return true
		}
	}
	return false
}

func (r *relayRun) requestIDString() string {
	if r.metrics == nil || r.metrics.ID == 0 {
		return ""
	}
	return strconv.FormatInt(r.metrics.ID, 10)
}

func (r *relayRun) baseExtensionInput() *extension.HookContextInput {
	reqType := ""
	stream := false
	if r.internalRequest != nil {
		reqType = string(r.internalRequest.RequestType)
		stream = r.internalRequest.Stream != nil && *r.internalRequest.Stream
	}
	reqModel := ""
	apiKeyID := 0
	var patchTracker *extension.HookPatchTracker
	var patchVersion int64
	if r.metrics != nil {
		// internalRequest.Model 会随尝试改变；逻辑模型与绑定匹配保持一致。
		reqModel = r.metrics.RequestModel
		apiKeyID = r.metrics.APIKeyID
		patchTracker = r.metrics.patchTracker
		patchVersion = r.metrics.patchVersion
	}
	in := &extension.HookContextInput{
		RequestID:              r.requestIDString(),
		PatchVersion:           patchVersion,
		PatchTracker:           patchTracker,
		APIKeyID:               apiKeyID,
		ClientProtocol:         string(r.inboundType),
		RequestModel:           reqModel,
		OriginalModel:          r.originalRequestModel,
		RequestType:            reqType,
		Stream:                 stream,
		InboundHeaders:         r.effectiveInboundHeaders(),
		InboundConversation:    r.stages.raw,
		NormalizedConversation: r.stages.normalized,
		SessionIDAvailable:     r.sessionIdentity.Available,
		SessionTrusted:         r.sessionIdentity.Trusted,
		SessionSource:          r.sessionIdentity.Source,
		SessionRef:             r.sessionIdentity.Ref,
	}
	if r.c != nil && r.c.Request != nil {
		if deadline, ok := r.c.Request.Context().Deadline(); ok {
			in.Deadline = deadline
		}
	}
	return in
}

func (r *relayRun) writeExtensionRejectError(status int, errType, message string) {
	if status < http.StatusBadRequest || status > 599 {
		status = http.StatusTooManyRequests
	}
	if errType == "" {
		errType = "extension_rejected"
	}
	if message == "" {
		message = "request rejected by extension policy"
	}
	var body []byte
	if r.c.Writer.Written() && strings.HasPrefix(strings.ToLower(r.c.Writer.Header().Get("Content-Type")), "text/event-stream") {
		body = relaySSEErrorBody(r.inboundType, llm.ErrorDetail{Type: errType, Message: message})
		if r.metrics != nil {
			r.metrics.InternalResponse = body
		}
		_ = r.writeSSEEvent(&httpclient.StreamEvent{Type: "error", Data: body})
		r.c.Abort()
		return
	}
	switch r.inboundType {
	case llm.APIFormatAnthropicMessage:
		body, _ = json.Marshal(map[string]any{
			"type": "error",
			"error": map[string]any{
				"type":    errType,
				"message": message,
			},
		})
	default:
		body, _ = json.Marshal(map[string]any{
			"error": map[string]any{
				"type":    errType,
				"message": message,
			},
		})
	}
	if r.metrics != nil {
		r.metrics.InternalResponse = body
	}
	r.c.Abort()
	r.c.Data(status, "application/json", body)
}

func (r *relayRun) setExtensionReject(v *extension.Verdict) {
	status := v.StatusCode
	if status < http.StatusBadRequest || status > 599 {
		status = http.StatusTooManyRequests
	}
	errType := "extension_rejected"
	if v.Reason != "" {
		errType = v.Reason
	}
	msg := v.Message
	if msg == "" {
		msg = extension.DescribeDecision(v)
	}
	r.extRejectedErr = &relayExtensionRejectError{
		statusCode: status,
		errType:    errType,
		message:    msg,
		reason:     v.Reason,
	}
}

func (r *relayRun) markExtSkippedChannel(channelID int) {
	if r.extSkippedChannels == nil {
		r.extSkippedChannels = make(map[int]struct{})
	}
	r.extSkippedChannels[channelID] = struct{}{}
}

func (r *relayRun) isExtSkippedChannel(channelID int) bool {
	if r.extSkippedChannels == nil {
		return false
	}
	_, ok := r.extSkippedChannels[channelID]
	return ok
}

// preparedOutboundAdapter 在发送门复用已冻结的出站请求，避免二次转换或重复参数追加。
type preparedOutboundAdapter struct {
	transformer.Outbound
	prepared *httpclient.Request
}

func (a *preparedOutboundAdapter) TransformRequest(ctx context.Context, request *llm.Request) (*httpclient.Request, error) {
	cloned := cloneHTTPRequestForDispatch(a.prepared)
	// Auth 已在准备阶段注入，置 nil 避免 pipeline 重复调用 FinalizeAuthHeaders 改写头。
	cloned.Auth = nil
	cloned.SkipInboundQueryMerge = true
	return cloned, nil
}

type preparedOutboundCustomExecutorAdapter struct {
	preparedOutboundAdapter
	custom pipeline.ChannelCustomizedExecutor
}

func (a *preparedOutboundCustomExecutorAdapter) CustomizeExecutor(exec pipeline.Executor) pipeline.Executor {
	return a.custom.CustomizeExecutor(exec)
}

func wrapPreparedOutbound(base transformer.Outbound, prepared *httpclient.Request) transformer.Outbound {
	wrapped := preparedOutboundAdapter{Outbound: base, prepared: prepared}
	if custom, ok := base.(pipeline.ChannelCustomizedExecutor); ok {
		return &preparedOutboundCustomExecutorAdapter{
			preparedOutboundAdapter: wrapped,
			custom:                  custom,
		}
	}
	return &wrapped
}

// applyOutboundClientAndChannelOptions 应用客户端 UA 回填与渠道参数覆盖/追加及自定义请求头。
func (ra *relayAttempt) applyOutboundClientAndChannelOptions(request *httpclient.Request) {
	if request.Headers == nil {
		request.Headers = make(http.Header)
	}
	clientHeaders := ra.clientHeaders
	if clientHeaders == nil && ra.c != nil && ra.c.Request != nil {
		clientHeaders = ra.c.Request.Header
	}
	if userAgent := clientHeaders.Get("User-Agent"); userAgent != "" {
		request.Headers.Set("User-Agent", userAgent)
	}
	ra.applyChannelRequestOptions(request)
}

// finalizeOutboundRawRequest 统一执行 UA 回填、渠道参数覆盖/追加与 DeepSeek reasoning_content 修复。
// 快速路径（无匹配扩展）直接调用，确保检查正文与实际发送正文一致。
func (ra *relayAttempt) finalizeOutboundRawRequest(request *httpclient.Request) {
	ra.applyOutboundClientAndChannelOptions(request)
	outboundFormat := ra.outboundFormat()
	req := ra.effectiveRequest()
	if ra.channel != nil && req != nil {
		thinkingEnabled := req.ReasoningEffort != "none"
		if _, err := ensureDeepSeekChatReasoningContent(
			request,
			outboundFormat,
			thinkingEnabled,
		); err != nil {
			log.Warnf("failed to preserve DeepSeek reasoning_content: %v", err)
		}
	}
}

func (r *relayRun) buildCandidateExtensionInput(item dbmodel.GroupItem, channel *dbmodel.Channel, usedKey dbmodel.ChannelKey, attemptNumber int) *extension.HookContextInput {
	in := r.baseExtensionInput()
	in.AttemptID = attemptNumber
	in.Route = &extension.RouteInfo{
		GroupID:        r.group.ID,
		GroupName:      r.group.Name,
		CandidateIndex: r.iter.Index(),
		CandidateCount: r.iter.Len(),
		ChannelID:      channel.ID,
		ChannelName:    channel.Name,
		ModelName:      item.ModelName,
		KeyID:          usedKey.ID,
		KeyRemark:      strings.TrimSpace(usedKey.Remark),
		AttemptNumber:  attemptNumber,
	}
	return in
}

type quotaLedgerKey struct {
	extensionID string
	scopeID     string
	sessionRef  string
}

type candidateQuota struct {
	quotaLedgerKey
	limit, unknown  *extension.CompiledBinding
	leaseTTLSeconds int
}

// 同一账本只预留一次，按首次匹配顺序处理不同账本，不修改共享绑定快照。
// 上限取最小值，同上限时拒绝优先；未知策略独立取拒绝优先，租期取最短值。
func mergeCandidateQuotas(bindings []*extension.CompiledBinding, rawSessionID string) []candidateQuota {
	indexes := make(map[quotaLedgerKey]int, len(bindings))
	quotas := make([]candidateQuota, 0, len(bindings))
	for _, b := range bindings {
		q := b.Quota
		if q == nil {
			continue
		}
		key := quotaLedgerKey{extensionID: b.Record.ExtensionID, scopeID: q.QuotaScopeID()}
		if rawSessionID != "" {
			key.sessionRef = extension.ComputeSessionRef(key.extensionID, key.scopeID, rawSessionID)
		}
		i, exists := indexes[key]
		if !exists {
			indexes[key] = len(quotas)
			quotas = append(quotas, candidateQuota{quotaLedgerKey: key, limit: b, unknown: b, leaseTTLSeconds: q.LeaseTTLSeconds})
			continue
		}
		merged := &quotas[i]
		limit := merged.limit
		if q.MaxCalls < limit.Quota.MaxCalls || (q.MaxCalls == limit.Quota.MaxCalls && b.Record.OnMismatch == "reject_request" && limit.Record.OnMismatch != "reject_request") {
			merged.limit = b
		}
		if q.OnUnknown == "reject_request" && merged.unknown.Quota.OnUnknown != "reject_request" {
			merged.unknown = b
		}
		merged.leaseTTLSeconds = min(merged.leaseTTLSeconds, q.LeaseTTLSeconds)
	}
	return quotas
}

func quotaFailure(b *extension.CompiledBinding, policy, reason, message string, status int) *extension.Verdict {
	v := &extension.Verdict{
		Action:     extension.ActionSkipCandidate,
		Reason:     reason,
		Message:    message,
		StatusCode: status,
	}
	if b != nil {
		v.BindingID = b.Record.ID
		v.ExtensionID = b.Record.ExtensionID
		v.Mode = b.Record.Mode
		// 已安装扩展绑定若配置 reject_request，必须具备 route.reject 权限；纯宿主 quota-only 绑定（b.Extension == nil）保持兼容。
		if policy == "reject_request" && (b.Extension == nil || b.Extension.GrantedPermissions.Has(extension.PermRouteReject)) {
			v.Action = extension.ActionRejectRequest
		}
		if b.Extension != nil {
			v.ExtensionVersion = b.Extension.Record.Version
		}
	}
	return v
}

func outboundQuotaUnavailable(b *extension.CompiledBinding, in *extension.HookContextInput) bool {
	if in == nil || in.OutboundConv == nil {
		return false
	}
	analysis := in.OutboundConv.Analysis()
	if analysis.Available {
		return false
	}
	if b != nil && b.Extension != nil && b.Extension.GrantedPermissions.Has(extension.PermConversationReadOutbound) {
		return true
	}
	return analysis.UnavailableReason != "unsupported_protocol"
}

func (r *relayRun) isObservedQuotaReached(ctx context.Context, extensionID, quotaScopeID, sessionRef string, maxCalls int64) (bool, error) {
	states, err := r.extManager.State().ListQuotaStates(ctx, extensionID, quotaScopeID, 200)
	if err != nil {
		return false, err
	}
	for _, st := range states {
		if st.SessionRef == sessionRef {
			return st.ChargedCalls+st.ReservedCalls >= maxCalls, nil
		}
	}
	if len(states) == 200 && db.GetDB() != nil {
		var row dbmodel.ExtensionSessionState
		err := db.GetDB().WithContext(ctx).
			Where("extension_id = ? AND quota_scope_id = ? AND session_ref = ?", extensionID, quotaScopeID, sessionRef).
			First(&row).Error
		if err == nil {
			return row.ChargedCalls+row.ReservedCalls >= maxCalls, nil
		}
	}
	return false, nil
}

func (r *relayRun) observeCandidateQuotas(ctx context.Context, bindings []*extension.CompiledBinding, in *extension.HookContextInput) {
	if len(bindings) == 0 || r.extManager == nil || r.extManager.State() == nil {
		return
	}
	rawSessionID := ""
	if r.sessionIdentity.Available && r.sessionIdentity.Trusted {
		rawSessionID = r.sessionIdentity.RawKey
	}
	for _, q := range mergeCandidateQuotas(bindings, rawSessionID) {
		if rawSessionID == "" {
			r.extManager.RecordQuotaDecision(ctx, in, q.unknown, extension.ActionSkipCandidate, "session_identity_unknown")
			continue
		}
		if outboundQuotaUnavailable(q.unknown, in) {
			r.extManager.RecordQuotaDecision(ctx, in, q.unknown, extension.ActionSkipCandidate, "context_unavailable")
			continue
		}
		reached, err := r.isObservedQuotaReached(ctx, q.extensionID, q.scopeID, q.sessionRef, q.limit.Quota.MaxCalls)
		if err == nil && reached {
			r.extManager.RecordQuotaDecision(ctx, in, q.limit, extension.ActionSkipCandidate, "session_limit_reached")
		}
	}
}

func (r *relayRun) reserveCandidateQuotas(ctx context.Context, bindings []*extension.CompiledBinding, channel *dbmodel.Channel, usedKey dbmodel.ChannelKey, in *extension.HookContextInput) ([]*extension.QuotaLease, *extension.Verdict) {
	if len(bindings) == 0 {
		return nil, nil
	}
	// 硬调用上限必须依赖可信会话身份；降级指纹或未映射的 previous_response_id 一律按 unknown 处理。
	rawSessionID := ""
	if r.sessionIdentity.Available && r.sessionIdentity.Trusted {
		rawSessionID = r.sessionIdentity.RawKey
	}
	var leases []*extension.QuotaLease
	rollbackAll := func() {
		for _, lease := range leases {
			_, _ = r.extManager.State().RollbackQuota(context.WithoutCancel(ctx), lease.DispatchID)
		}
	}
	failure := func(b *extension.CompiledBinding, policy, reason, message string, status int) ([]*extension.QuotaLease, *extension.Verdict) {
		rollbackAll()
		verdict := quotaFailure(b, policy, reason, message, status)
		r.extManager.RecordQuotaDecision(ctx, in, b, verdict.Action, reason)
		return nil, verdict
	}
	for _, q := range mergeCandidateQuotas(bindings, rawSessionID) {
		if outboundQuotaUnavailable(q.unknown, in) {
			return failure(q.unknown, q.unknown.Quota.OnUnknown, "context_unavailable",
				"outbound conversation context unavailable", http.StatusBadRequest)
		}
		if rawSessionID == "" {
			return failure(q.unknown, q.unknown.Quota.OnUnknown, "session_identity_unknown",
				"session identity is required for quota-protected channel", http.StatusBadRequest)
		}
		lease, allowed, err := r.extManager.State().ReserveQuota(ctx, extension.ReserveQuotaInput{
			ExtensionID:     q.extensionID,
			QuotaScopeID:    q.scopeID,
			SessionRef:      q.sessionRef,
			MaxCalls:        q.limit.Quota.MaxCalls,
			RequestID:       r.metrics.ID,
			ChannelID:       channel.ID,
			ChannelKeyID:    usedKey.ID,
			LeaseTTLSeconds: q.leaseTTLSeconds,
		})
		if err != nil {
			return failure(q.unknown, q.unknown.Quota.OnUnknown, "quota_ledger_error",
				"quota ledger unavailable", http.StatusServiceUnavailable)
		}
		if !allowed {
			return failure(q.limit, q.limit.Record.OnMismatch, "session_limit_reached",
				fmt.Sprintf("session has reached the %d call limit for this channel", q.limit.Quota.MaxCalls), http.StatusTooManyRequests)
		}
		leases = append(leases, lease)
		r.extManager.RecordQuotaDecision(ctx, in, q.limit, extension.ActionReserveQuota, "quota_reserved")
	}
	return leases, nil
}

// prepareCandidateWithExtensions 在首个 SSE 心跳、真实尝试登记与 transport 发包前完成：
// beforeOutboundTransform -> outAdapter.TransformRequest -> applyChannelRequestOptions -> onOutboundRequest -> beforeDispatch -> ReserveQuota。
func (r *relayRun) prepareCandidateWithExtensions(
	ctx context.Context,
	item dbmodel.GroupItem,
	channel *dbmodel.Channel,
	usedKey dbmodel.ChannelKey,
	outAdapter transformer.Outbound,
	scope extension.BindingScope,
	in *extension.HookContextInput,
	debugStages *op.RelayLogDebugStages,
) (*httpclient.Request, *llm.Request, string, string, []*extension.QuotaLease, *extension.Verdict, error) {
	candReq := cloneLLMRequestShallow(r.internalRequest)
	candReq.Model = item.ModelName

	hasBeforeOutboundTransform := r.extSnapshot.HasHook(extension.HookBeforeOutboundTransform)
	if hasBeforeOutboundTransform || r.metrics.DebugEnabled {
		normBytes, err := json.Marshal(filterRequestForLog(candReq))
		if err == nil {
			if r.metrics.DebugEnabled {
				debugStages.BeforeTransform = normBytes
				if hasBeforeOutboundTransform {
					debugStages.Normalized = normBytes
				}
			}
			if hasBeforeOutboundTransform {
				v := r.extManager.RunBeforeOutboundTransform(ctx, r.extSnapshot, scope, in, normBytes)
				if r.metrics.DebugEnabled && v.BodyModified {
					debugStages.Normalized = v.Body
				}
				if v.Action == extension.ActionRejectRequest || v.Action == extension.ActionStop || v.Action == extension.ActionSkipCandidate || v.Action == extension.ActionDeferCandidate {
					return nil, nil, "", "", nil, v, nil
				}
				if v.BodyModified && len(v.Body) > 0 {
					var patched llm.Request
					if err := json.Unmarshal(v.Body, &patched); err != nil {
						return nil, nil, "", "", nil, &extension.Verdict{
							Action: extension.ActionSkipCandidate,
							Reason: "transform_unmarshal_error",
						}, nil
					}
					patched.RawRequest = candReq.RawRequest
					patched.Model = item.ModelName
					preserveImageRequestBinaryFields(&patched, candReq)
					candReq = &patched
				}
				if v.BodyModified && r.metrics != nil {
					r.metrics.patchVersion++
					in.PatchVersion = r.metrics.patchVersion
				}
			}
		}
	}

	// 与普通 pipeline 一致，在标准化改写完成后、出站正文冻结前补齐流式用量。
	candReq, err := stream.EnsureUsage().OnInboundLlmRequest(ctx, candReq)
	if err != nil {
		return nil, nil, "", "", nil, nil, err
	}
	httpReq, err := outAdapter.TransformRequest(ctx, candReq)
	if err != nil {
		return nil, nil, "", "", nil, nil, err
	}
	httpReq = httpclient.MergeInboundRequest(httpReq, candReq.RawRequest)
	httpReq, err = httpclient.FinalizeAuthHeaders(httpReq)
	if err != nil {
		return nil, nil, "", "", nil, nil, err
	}

	// Step A: 渠道参数覆盖/追加与自定义头；仅借用入站头，独立记录渠道参数，避免污染其他候选。
	scratchMetrics := &RelayMetrics{}
	scratch := &relayAttempt{
		relayRun:       &relayRun{c: r.c, clientHeaders: r.clientHeaders, metrics: scratchMetrics},
		outAdapter:     outAdapter,
		channel:        channel,
		attemptRequest: candReq,
	}
	scratch.applyOutboundClientAndChannelOptions(httpReq)

	isJSON := isJSONContentType(httpReq.Headers.Get("Content-Type") + " " + httpReq.ContentType)
	// 同一适配器可发送聊天、嵌入或图片请求，优先使用转换后的实际协议。
	in.OutboundProtocol = cmp.Or(httpReq.APIFormat, string(outAdapter.APIFormat()))
	in.OutboundConv = conversation.NewSnapshot(in.OutboundProtocol, httpReq.Body, conversation.SourceOutbound, conversation.AnalyzeOptions{NonJSON: !isJSON})

	// Step B: 执行 onOutboundRequest（可改写 JSON 正文与许可头）。
	bodyModified := false
	if r.extSnapshot.HasHook(extension.HookOnOutboundRequest) {
		v := r.extManager.RunOnOutboundRequest(ctx, r.extSnapshot, scope, in, httpReq.Body, httpReq.Headers, isJSON)
		if v.Action == extension.ActionRejectRequest || v.Action == extension.ActionStop || v.Action == extension.ActionSkipCandidate || v.Action == extension.ActionDeferCandidate {
			return nil, nil, "", "", nil, v, nil
		}
		if v.BodyModified {
			httpReq.Body = v.Body
			httpReq.Headers.Del("Content-Length")
			bodyModified = true
		}
		if (v.BodyModified || v.HeadersModified) && r.metrics != nil {
			r.metrics.patchVersion++
			in.PatchVersion = r.metrics.patchVersion
		}
	}

	// Step C: 协议修补与冻结（DeepSeek reasoning_content 修补、Content-Length 清理）；
	// 凡 Step B 或协议修补发生改写，必须重算 OutboundConv 并刷新 OutboundBody / OutboundHeaders。
	deepSeekModified := false
	if channel != nil && candReq != nil {
		thinkingEnabled := candReq.ReasoningEffort != "none"
		var patchErr error
		deepSeekModified, patchErr = ensureDeepSeekChatReasoningContent(
			httpReq,
			scratch.outboundFormat(),
			thinkingEnabled,
		)
		if patchErr != nil {
			log.Warnf("failed to preserve DeepSeek reasoning_content: %v", patchErr)
		}
		if deepSeekModified {
			httpReq.Headers.Del("Content-Length")
		}
	}

	isJSON = isJSONContentType(httpReq.Headers.Get("Content-Type") + " " + httpReq.ContentType)
	if bodyModified || deepSeekModified {
		in.OutboundConv = conversation.NewSnapshot(in.OutboundProtocol, httpReq.Body, conversation.SourceOutbound, conversation.AnalyzeOptions{NonJSON: !isJSON})
	}
	in.OutboundHeaders = httpReq.Headers.Clone()
	in.OutboundBody = httpReq.Body
	in.OutboundIsJSON = isJSON

	// Step D: 执行只读 beforeDispatch 与配额预留 / observe 假设审计。
	dispatchVerdict := r.extManager.RunBeforeDispatch(ctx, r.extSnapshot, scope, in)
	if dispatchVerdict.Action == extension.ActionRejectRequest || dispatchVerdict.Action == extension.ActionStop || dispatchVerdict.Action == extension.ActionSkipCandidate || dispatchVerdict.Action == extension.ActionDeferCandidate {
		return nil, nil, "", "", nil, dispatchVerdict, nil
	}

	r.observeCandidateQuotas(ctx, dispatchVerdict.ObserveQuotaBindings, in)
	leases, quotaVerdict := r.reserveCandidateQuotas(ctx, dispatchVerdict.QuotaBindings, channel, usedKey, in)
	if quotaVerdict != nil {
		return nil, nil, "", "", nil, quotaVerdict, nil
	}

	return httpReq, candReq, scratchMetrics.ParamOverride, scratchMetrics.ParamAppend, leases, nil, nil
}

func (ra *relayAttempt) chargeQuotaLeases(ctx context.Context) error {
	if len(ra.quotaLeases) == 0 || ra.extManager == nil {
		return nil
	}
	ra.quotaMu.Lock()
	defer ra.quotaMu.Unlock()
	if ra.quotaCharged {
		return errors.New("duplicate dispatch prevented for charged quota lease")
	}
	ids := make([]string, len(ra.quotaLeases))
	for i, lease := range ra.quotaLeases {
		if lease.Settled {
			return errors.New("quota lease already settled")
		}
		ids[i] = lease.DispatchID
	}
	charged, err := ra.extManager.State().ChargeQuota(ctx, ids...)
	if err != nil {
		return fmt.Errorf("quota charge failed: %w", err)
	}
	if !charged {
		return errors.New("quota lease expired or already consumed")
	}
	for _, lease := range ra.quotaLeases {
		lease.Charged = true
	}
	ra.quotaCharged = true
	return nil
}

func (ra *relayAttempt) finalizeQuotaLeases(ctx context.Context, fwdErr error) {
	if len(ra.quotaLeases) == 0 || ra.extManager == nil {
		return
	}
	ra.quotaMu.Lock()
	defer ra.quotaMu.Unlock()
	bgCtx := context.WithoutCancel(ctx)
	for _, lease := range ra.quotaLeases {
		if lease.Settled {
			continue
		}
		if !lease.Charged {
			_, _ = ra.extManager.State().RollbackQuota(bgCtx, lease.DispatchID)
			lease.Settled = true
			continue
		}
		status := extension.QuotaCompleted
		if fwdErr != nil {
			if errors.Is(fwdErr, context.Canceled) || errors.Is(fwdErr, context.DeadlineExceeded) {
				status = extension.QuotaUnknown
			} else {
				status = extension.QuotaFailed
			}
		}
		_ = ra.extManager.State().SettleQuota(bgCtx, lease.DispatchID, status)
		lease.Settled = true
	}
}

func (r *relayRun) resolveSessionAndInboundConversation(ctx context.Context, groupID int) error {
	if !r.hasExtensionWork() {
		return nil
	}
	var rawBody []byte
	if r.internalRequest != nil && r.internalRequest.RawRequest != nil {
		rawBody = r.internalRequest.RawRequest.Body
	}
	apiKeyID := 0
	if r.metrics != nil {
		apiKeyID = r.metrics.APIKeyID
	}
	r.sessionIdentity = conversation.ResolveIdentity(
		apiKeyID,
		r.effectiveInboundHeaders(),
		rawBody,
		string(r.inboundType),
		r.extManager.ResponseChain(),
	)
	if r.stages.normalized == nil {
		r.stages.normalized = conversation.NewNormalizedSnapshot(filterRequestForLog(r.internalRequest))
	}
	if r.extSnapshot.HasHook(extension.HookOnSessionResolved) {
		in := r.baseExtensionInput()
		v := r.extManager.RunOnSessionResolved(ctx, r.extSnapshot, groupID, in)
		if v.Action == extension.ActionRejectRequest || v.Action == extension.ActionStop {
			r.setExtensionReject(v)
			return r.extRejectedErr
		}
	}
	return nil
}

func applyGroupRankProvider(ctx context.Context, extMgr *extension.Manager, extSnap *extension.Snapshot, group dbmodel.Group, requestModel string, iter *balancer.Iterator) {
	if extMgr == nil || extSnap == nil || extSnap.DisableExtensions || iter == nil || iter.Len() == 0 {
		return
	}
	if len(extSnap.Providers[extension.ProviderGroupRank]) == 0 {
		return
	}
	rawCandidates := iter.Candidates()
	summaries := make([]extension.CandidateSummary, len(rawCandidates))
	for i, c := range rawCandidates {
		summaries[i] = extension.CandidateSummary{
			ChannelID:      c.ChannelID,
			ModelName:      c.ModelName,
			Priority:       c.Priority,
			Weight:         c.Weight,
			RateMultiplier: c.RateMultiplier,
		}
	}
	res, err := extMgr.InvokeGroupRank(ctx, extension.GroupRankInput{
		GroupID:      group.ID,
		GroupName:    group.Name,
		Mode:         int(group.Mode),
		RequestModel: requestModel,
		Candidates:   summaries,
	})
	if err != nil || res == nil || len(res.Order) == 0 {
		return
	}
	iter.FilterAndReorder(nil, res.Order)
}

func (r *relayRun) runBeforeRouteExtensions(ctx context.Context, groupID int, iter *balancer.Iterator) error {
	if !r.hasExtensionWork() || !r.extSnapshot.HasHook(extension.HookBeforeRoute) {
		return nil
	}
	in := r.baseExtensionInput()
	rawCandidates := iter.Candidates()
	summaries := make([]extension.CandidateSummary, len(rawCandidates))
	for i, c := range rawCandidates {
		summaries[i] = extension.CandidateSummary{
			ChannelID:      c.ChannelID,
			ModelName:      c.ModelName,
			Priority:       c.Priority,
			Weight:         c.Weight,
			RateMultiplier: c.RateMultiplier,
		}
	}
	in.Candidates = summaries
	v, err := r.extManager.RunBeforeRoute(ctx, r.extSnapshot, groupID, in)
	if err != nil {
		return err
	}
	if v.Action == extension.ActionRejectRequest || v.Action == extension.ActionStop {
		r.setExtensionReject(v)
		return r.extRejectedErr
	}
	if len(v.SkipChannelIDs) > 0 || len(v.CandidateOrder) > 0 {
		iter.FilterAndReorder(func(item dbmodel.GroupItem) bool {
			return !slices.Contains(v.SkipChannelIDs, item.ChannelID)
		}, v.CandidateOrder)
	}
	return nil
}

func (r *relayRun) notifyAttemptFinished(ctx context.Context, ra *relayAttempt, status string, statusCode int, durationMS int64, errCode string) {
	if !r.hasExtensionWork() || !r.extSnapshot.HasHook(extension.HookOnAttemptFinished) {
		return
	}
	scope := extension.BindingScope{
		ChannelID: ra.channel.ID,
		GroupID:   r.group.ID,
		ModelName: r.metrics.RequestModel,
		APIKeyID:  r.metrics.APIKeyID,
	}
	in := ra.buildAttemptHookInput()
	in.AttemptResult = &extension.AttemptSummary{
		Status:             status,
		UpstreamStatusCode: statusCode,
		DurationMS:         durationMS,
		ErrorCode:          errCode,
	}
	r.extManager.RunNotificationHook(ctx, r.extSnapshot, extension.HookOnAttemptFinished, scope, in)
}

func (r *relayRun) notifyRequestFinished(ctx context.Context, success bool) {
	if !r.hasExtensionWork() || !r.extSnapshot.HasHook(extension.HookOnRequestFinished) {
		return
	}
	scope := extension.BindingScope{
		GroupID:   r.group.ID,
		ModelName: r.metrics.RequestModel,
		APIKeyID:  r.metrics.APIKeyID,
	}
	in := r.baseExtensionInput()
	s := success
	in.RequestSuccess = &s
	in.RequestDurationMS = time.Since(r.metrics.StartTime).Milliseconds()
	r.extManager.RunNotificationHook(ctx, r.extSnapshot, extension.HookOnRequestFinished, scope, in)
}

// runInboundRawExtension 在入站解析前运行 onRequestReceived。
func (s *inboundStages) runInboundRawExtension(c *gin.Context, inboundType llm.APIFormat, httpRequest *httpclient.Request, extMgr *extension.Manager, snap *extension.Snapshot) (*relayExtensionRejectError, error) {
	st := getOrInitInboundExtState(c, extMgr, snap)
	isJSON := isJSONContentType(httpRequest.Headers.Get("Content-Type") + " " + httpRequest.ContentType)
	if isJSON {
		s.rawJSON = httpRequest.Body
		var peek struct {
			Model string `json:"model"`
		}
		_ = json.Unmarshal(httpRequest.Body, &peek)
		st.originalModel = strings.TrimSpace(peek.Model)
	}
	if snap.NeedsInboundConversation() {
		s.raw = conversation.NewSnapshot(string(inboundType), s.rawJSON, conversation.SourceInbound, conversation.AnalyzeOptions{NonJSON: !isJSON})
	}
	if !isJSON || extMgr == nil || !snap.HasHook(extension.HookOnRequestReceived) {
		return nil, nil
	}
	in := &extension.HookContextInput{
		RequestID:           strconv.FormatInt(relayRequestID(c), 10),
		PatchVersion:        st.patchVersion,
		PatchTracker:        st.patchTracker,
		APIKeyID:            c.GetInt("api_key_id"),
		ClientProtocol:      string(inboundType),
		RequestModel:        st.originalModel,
		OriginalModel:       st.originalModel,
		InboundHeaders:      httpRequest.Headers,
		RawInboundBody:      httpRequest.Body,
		InboundConversation: s.raw,
	}
	v, err := extMgr.RunInboundHook(c.Request.Context(), snap, extension.HookOnRequestReceived, in, httpRequest.Body, extension.PatchOptions{RejectRootOp: true})
	if err != nil {
		return nil, err
	}
	if v.Action == extension.ActionRejectRequest || v.Action == extension.ActionStop {
		status := v.StatusCode
		if status < http.StatusBadRequest || status > 599 {
			status = http.StatusBadRequest
		}
		return &relayExtensionRejectError{
			statusCode: status,
			errType:    v.Reason,
			message:    v.Message,
			reason:     v.Reason,
		}, nil
	}
	if v.BodyModified {
		st.patchVersion++
		httpRequest.Body = v.Body
		httpRequest.Headers.Del("Content-Length")
		if c.Request != nil {
			c.Request.ContentLength = int64(len(v.Body))
		}
	}
	return nil, nil
}

// runInboundParsedExtension 在标准化解析后、最终模型授权与分组解析前运行 onRequestParsed。
func (s *inboundStages) runInboundParsedExtension(c *gin.Context, inboundType llm.APIFormat, internalRequest *llm.Request, rawHeaders http.Header, extMgr *extension.Manager, snap *extension.Snapshot) (*llm.Request, *relayExtensionRejectError, error) {
	if extMgr == nil || snap == nil || !snap.HasHook(extension.HookOnRequestParsed) {
		return internalRequest, nil, nil
	}
	body, err := json.Marshal(filterRequestForLog(internalRequest))
	if err != nil {
		return internalRequest, nil, nil
	}
	st := getOrInitInboundExtState(c, extMgr, snap)
	origModel := internalRequest.Model
	if st.originalModel != "" {
		origModel = st.originalModel
	}
	s.normalized = conversation.NewSnapshot(string(inboundType), body, conversation.SourceNormalized, conversation.AnalyzeOptions{})
	in := &extension.HookContextInput{
		RequestID:              strconv.FormatInt(relayRequestID(c), 10),
		PatchVersion:           st.patchVersion,
		PatchTracker:           st.patchTracker,
		APIKeyID:               c.GetInt("api_key_id"),
		ClientProtocol:         string(inboundType),
		RequestModel:           internalRequest.Model,
		OriginalModel:          origModel,
		RequestType:            string(internalRequest.RequestType),
		Stream:                 internalRequest.Stream != nil && *internalRequest.Stream,
		InboundHeaders:         rawHeaders,
		NormalizedBody:         body,
		InboundConversation:    s.raw,
		NormalizedConversation: s.normalized,
	}
	v, err := extMgr.RunInboundHook(c.Request.Context(), snap, extension.HookOnRequestParsed, in, body, extension.PatchOptions{RejectRootOp: true})
	if err != nil {
		return internalRequest, nil, err
	}
	if v.Action == extension.ActionRejectRequest || v.Action == extension.ActionStop {
		status := v.StatusCode
		if status < http.StatusBadRequest || status > 599 {
			status = http.StatusBadRequest
		}
		return internalRequest, &relayExtensionRejectError{
			statusCode: status,
			errType:    v.Reason,
			message:    v.Message,
			reason:     v.Reason,
		}, nil
	}
	if v.BodyModified && !bytes.Equal(v.Body, body) {
		var patched llm.Request
		if err := json.Unmarshal(v.Body, &patched); err != nil {
			return internalRequest, nil, err
		}
		st.patchVersion++
		patched.RawRequest = internalRequest.RawRequest
		preserveImageRequestBinaryFields(&patched, internalRequest)
		s.beforeParsedPatch = body
		s.normalized = conversation.NewNormalizedSnapshot(filterRequestForLog(&patched))
		return &patched, nil, nil
	}
	return internalRequest, nil, nil
}

func (ra *relayAttempt) extensionScope() extension.BindingScope {
	return extension.BindingScope{
		ChannelID: ra.channel.ID,
		GroupID:   ra.group.ID,
		ModelName: ra.metrics.RequestModel,
		APIKeyID:  ra.metrics.APIKeyID,
	}
}

func (ra *relayAttempt) buildAttemptHookInput() *extension.HookContextInput {
	in := ra.buildCandidateExtensionInput(
		dbmodel.GroupItem{ChannelID: ra.channel.ID, ModelName: ra.effectiveRequest().Model},
		ra.channel,
		ra.usedKey,
		ra.attemptIndex+1,
	)
	in.Route.Audit = ra.auditCorrelation
	return in
}

func (ra *relayAttempt) runOnOutboundResponseExtension(ctx context.Context, response *httpclient.Response) (*httpclient.Response, bool) {
	if response == nil || !ra.hasExtensionWork() || !ra.extSnapshot.HasHook(extension.HookOnOutboundResponse) {
		return response, false
	}
	contentType := ""
	if response.Headers != nil {
		contentType = response.Headers.Get("Content-Type")
	}
	isJSON := isJSONContentType(contentType)
	in := ra.buildAttemptHookInput()
	in.ResponseStatusCode = response.StatusCode
	in.ResponseHeaders = response.Headers
	in.ResponseBody = response.Body
	in.ResponseIsJSON = isJSON
	v := ra.extManager.RunOnOutboundResponse(ctx, ra.extSnapshot, ra.extensionScope(), in, response.Body, isJSON)
	if !v.BodyModified {
		return response, false
	}
	cloned := *response
	cloned.Body = v.Body
	if cloned.Headers != nil {
		cloned.Headers = cloned.Headers.Clone()
		cloned.Headers.Del("Content-Length")
	}
	return &cloned, true
}

func (ra *relayAttempt) runOnStreamEventExtension(ctx context.Context, session *extension.StreamSession, event *httpclient.StreamEvent, index int, isTerminal bool) (*httpclient.StreamEvent, bool) {
	if event == nil || session == nil {
		return event, false
	}
	v := session.Process(ctx, event.Type, event.Data, isTerminal, index)
	if !v.BodyModified || isTerminal {
		return event, false
	}
	cloned := *event
	cloned.Data = v.Body
	return &cloned, true
}

func (ra *relayAttempt) runOnErrorExtension(ctx context.Context, statusCode int, fwdErr error, responseCommitted, canRetry bool) *extension.Verdict {
	if fwdErr == nil || !ra.hasExtensionWork() || !ra.extSnapshot.HasHook(extension.HookOnError) {
		return nil
	}
	in := ra.buildAttemptHookInput()
	errType := "upstream_error"
	if source := relayErrorSource(fwdErr); source != nil {
		detail := relayClientErrorDetail(source)
		if detail.Type != "" {
			errType = detail.Type
		}
		if statusCode == 0 {
			statusCode = source.statusCode
		}
	}
	in.ErrorInfo = &extension.ErrorSummary{
		StatusCode:        statusCode,
		Message:           compactRelayMessage(fwdErr.Error()),
		ErrorType:         errType,
		Retryable:         ctx.Err() == nil && canRetry,
		ResponseCommitted: responseCommitted,
	}
	return ra.extManager.RunOnError(ctx, ra.extSnapshot, ra.extensionScope(), in)
}
