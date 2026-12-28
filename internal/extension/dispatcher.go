package extension

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bestruirui/octopus/internal/extension/conversation"
	"github.com/bestruirui/octopus/internal/model"
)

const maxPatchTrackerEntries = 10000

type patchTrackerKey struct {
	RequestID   string
	AttemptID   int
	Hook        Hook
	ExtensionID string
	BindingID   int64
}

// HookPatchTracker 追踪 (request_id, attempt_id, hook, extension_id, binding_id, patch_version)，防止重复提交同版本补丁。
type HookPatchTracker struct {
	mu      sync.Mutex
	entries map[patchTrackerKey]map[int64]struct{}
}

// NewHookPatchTracker 构造补丁防重放追踪器。
func NewHookPatchTracker() *HookPatchTracker {
	return &HookPatchTracker{
		entries: make(map[patchTrackerKey]map[int64]struct{}),
	}
}

// CheckAndRecord 检查并记录一次补丁应用；若同版本已提交或版本倒退则返回 false。
func (t *HookPatchTracker) CheckAndRecord(requestID string, attemptID int, hook Hook, extensionID string, bindingID int64, patchVersion int64) bool {
	if t == nil {
		return true
	}
	key := patchTrackerKey{
		RequestID:   requestID,
		AttemptID:   attemptID,
		Hook:        hook,
		ExtensionID: extensionID,
		BindingID:   bindingID,
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.entries) >= maxPatchTrackerEntries {
		removed := 0
		for k := range t.entries {
			delete(t.entries, k)
			removed++
			if removed >= maxPatchTrackerEntries/10 {
				break
			}
		}
	}
	versions := t.entries[key]
	if versions == nil {
		versions = make(map[int64]struct{})
		t.entries[key] = versions
	}
	if _, dup := versions[patchVersion]; dup {
		return false
	}
	for prev := range versions {
		if patchVersion <= prev {
			return false
		}
	}
	versions[patchVersion] = struct{}{}
	return true
}

// ClearRequest 清理指定请求关联的防重放条目。
func (t *HookPatchTracker) ClearRequest(requestID string) {
	if t == nil || requestID == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for k := range t.entries {
		if k.RequestID == requestID {
			delete(t.entries, k)
		}
	}
}

func (m *Manager) checkPatchReplay(in *HookContextInput, hook Hook, b *CompiledBinding) bool {
	if in == nil || b == nil {
		return true
	}
	tracker := in.PatchTracker
	if tracker == nil && m != nil && (in.RequestID != "" || in.PatchVersion > 0) {
		tracker = m.patchTracker
	}
	if tracker == nil {
		return true
	}
	return tracker.CheckAndRecord(in.RequestID, in.AttemptID, hook, b.Record.ExtensionID, b.Record.ID, in.PatchVersion)
}

// Verdict 表示宿主对一个扩展阶段执行结果的统一裁决。
type Verdict struct {
	Action                DecisionAction
	Reason                string
	SkipScope             string
	Message               string
	StatusCode            int
	BindingID             int64
	ExtensionID           string
	ExtensionVersion      string
	Mode                  string
	AlgorithmVersion      string
	Fields                map[string]any
	Metrics               map[string]float64
	Body                  []byte
	BodyModified          bool
	HeadersModified       bool
	CandidateOrder        []int
	SkipChannelIDs        []int
	QuotaBindings         []*CompiledBinding
	ObserveQuotaBindings  []*CompiledBinding
	ReserveQuotaRequested bool
}

// AttemptDecision 把裁决摘要转换为可挂在日志试图记录上的脱敏结构体。
func (v *Verdict) AttemptDecision(hook Hook) *model.AttemptExtensionDecision {
	if v == nil || v.ExtensionID == "" {
		return nil
	}
	return &model.AttemptExtensionDecision{
		ExtensionID:      v.ExtensionID,
		ExtensionVersion: v.ExtensionVersion,
		BindingID:        v.BindingID,
		Hook:             string(hook),
		Action:           string(v.Action),
		Reason:           v.Reason,
		Mode:             v.Mode,
		AlgorithmVersion: v.AlgorithmVersion,
		Fields:           v.Fields,
	}
}

// MatchBindings 返回满足当前作用域且按 priority/extID/bindingID 排序的绑定。
func (s *Snapshot) MatchBindings(scope BindingScope) []*CompiledBinding {
	if s == nil || len(s.Bindings) == 0 {
		return nil
	}
	var out []*CompiledBinding
	for _, b := range s.Bindings {
		if b.Record.Enabled && b.Match.Matches(scope) {
			out = append(out, b)
		}
	}
	return out
}

// MatchRequestBindings 返回请求级（候选选定前）匹配的绑定。
func (s *Snapshot) MatchRequestBindings(groupID int, modelName string, apiKeyID int) []*CompiledBinding {
	if s == nil || len(s.Bindings) == 0 {
		return nil
	}
	var out []*CompiledBinding
	for _, b := range s.Bindings {
		if b.Record.Enabled && b.Match.MatchesRequest(groupID, modelName, apiKeyID) {
			out = append(out, b)
		}
	}
	return out
}

func (m *Manager) buildCallbacks(ae *ActiveExtension, in *HookContextInput) HostCallbacks {
	return HostCallbacks{
		GetSafeHeader: func(name string) (string, bool) {
			if ae.GrantedPermissions.Has(PermRequestReadHeaders) {
				if val, ok := GetSafeHeader(in.InboundHeaders, name); ok {
					return val, true
				}
			}
			return "", false
		},
		KVGet: func(ctx context.Context, scope, key string) (any, int64, bool, error) {
			return m.state.KVGet(ctx, ae.Record.ID, scope, key)
		},
		KVPut: func(ctx context.Context, scope, key string, value any, ttlSeconds int64) (int64, error) {
			return m.state.KVPut(ctx, ae.Record.ID, scope, key, value, ttlSeconds)
		},
		KVDelete: func(ctx context.Context, scope, key string) error {
			return m.state.KVDelete(ctx, ae.Record.ID, scope, key)
		},
		KVCAS: func(ctx context.Context, scope, key string, expectedVersion int64, value any, ttlSeconds int64) (bool, int64, error) {
			return m.state.KVCompareAndSwap(ctx, ae.Record.ID, scope, key, expectedVersion, value, ttlSeconds)
		},
	}
}

func (m *Manager) recordAudit(ctx context.Context, reqID int64, b *CompiledBinding, route *RouteInfo, hook Hook, action DecisionAction, reason, errCode, algoVer string, fields map[string]any, duration time.Duration, originalModel string) {
	m.recordAuditWithContext(context.WithoutCancel(ctx), reqID, b, route, hook, action, reason, errCode, algoVer, fields, duration, originalModel, false)
}

func (m *Manager) recordAuditContext(ctx context.Context, reqID int64, b *CompiledBinding, route *RouteInfo, hook Hook, action DecisionAction, reason, errCode, algoVer string, fields map[string]any, duration time.Duration, originalModel string) {
	m.recordAuditWithContext(ctx, reqID, b, route, hook, action, reason, errCode, algoVer, fields, duration, originalModel, true)
}

func (m *Manager) recordAuditWithContext(ctx context.Context, reqID int64, b *CompiledBinding, route *RouteInfo, hook Hook, action DecisionAction, reason, errCode, algoVer string, fields map[string]any, duration time.Duration, originalModel string, stream bool) {
	if m == nil || m.audit == nil {
		return
	}
	parsedReqID, _ := strconv.ParseInt(reqIDStringOrEmpty(reqID), 10, 64)
	extID := ""
	extVer := ""
	var extRevision int64
	var bindID, bindRev int64
	mode := "enforce"
	if b != nil {
		extID = b.Record.ExtensionID
		bindID = b.Record.ID
		bindRev = b.Record.Revision
		mode = b.Record.Mode
		if b.Extension != nil {
			extVer = b.Extension.Record.Version
			extRevision = b.Extension.Record.Revision
		}
	}
	var candChannelID, candKeyID int
	var correlation *AuditCorrelation
	if route != nil {
		correlation = route.Audit
		candChannelID = route.ChannelID
		candKeyID = route.KeyID
	}
	if stream && correlation != nil {
		// 流已进入 dispatch：复制固定关联，不在 DB I/O 期间与异步订阅互相持锁。
		correlation.mu.Lock()
		frozen := &AuditCorrelation{candidateID: correlation.candidateID, dispatchID: correlation.dispatchID}
		correlation.mu.Unlock()
		correlation = frozen
	}
	_ = m.audit.recordCandidate(ctx, model.ExtensionAudit{
		RequestID:          parsedReqID,
		ExtensionID:        extID,
		ExtensionVersion:   extVer,
		ExtensionRevision:  extRevision,
		BindingID:          bindID,
		BindingRevision:    bindRev,
		CandidateChannelID: candChannelID,
		CandidateKeyID:     candKeyID,
		Hook:               string(hook),
		Mode:               mode,
		Decision:           string(action),
		Reason:             reason,
		OriginalModel:      originalModel,
		AlgorithmVersion:   algoVer,
		FieldsJSON:         EncodeAuditFields(fields),
		DurationMS:         duration.Milliseconds(),
		ErrorCode:          errCode,
		CreatedAt:          time.Now().Unix(),
	}, correlation)
}

// RecordQuotaDecision 记录宿主账本裁决，与脚本的 beforeDispatch 决策使用同一候选关联。
func (m *Manager) RecordQuotaDecision(ctx context.Context, in *HookContextInput, b *CompiledBinding, action DecisionAction, reason string) {
	if in == nil {
		in = &HookContextInput{}
	}
	m.recordAudit(ctx, parseRequestID(in.RequestID), b, in.Route, HookBeforeDispatch, action, reason, "", in.OutboundConv.AlgorithmVersion(), nil, 0, in.OriginalModel)
}

func reqIDStringOrEmpty(id int64) string {
	if id <= 0 {
		return ""
	}
	return strconv.FormatInt(id, 10)
}

func parseRequestID(s string) int64 {
	id, _ := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	return id
}

func effectiveFailureAction(b *CompiledBinding, hook Hook) (DecisionAction, bool) {
	if b != nil && b.Record.Mode == "observe" {
		return ActionPass, false
	}
	if b != nil && b.Extension != nil && b.Extension.Manifest != nil {
		if policy, ok := b.Extension.Manifest.FailurePolicy[hook]; ok {
			switch policy {
			case "fail_open":
				return ActionPass, false
			case "reject_request":
				return ActionRejectRequest, true
			case "skip_candidate", "fail_closed":
				return ActionSkipCandidate, true
			}
		}
	}
	if !IsHookFailClosedDefault(hook) {
		return ActionPass, false
	}
	if b != nil && b.Record.OnMismatch == "reject_request" {
		return ActionRejectRequest, true
	}
	return ActionSkipCandidate, true
}

func mergeVerdictMetrics(current *Verdict, metrics map[string]float64) {
	if current == nil || len(metrics) == 0 {
		return
	}
	if current.Metrics == nil {
		current.Metrics = make(map[string]float64, len(metrics))
	}
	for k, v := range metrics {
		current.Metrics[k] = v
	}
}

func mergeVerdictPriority(current *Verdict, nextAction DecisionAction, reason, msg string, status int, b *CompiledBinding, algoVer string, fields map[string]any, scope string, metrics map[string]float64) {
	mergeVerdictMetrics(current, metrics)
	if nextAction == ActionPass {
		return
	}
	if current.Action == ActionRejectRequest || current.Action == ActionStop {
		return
	}
	if current.Action == ActionSkipCandidate && nextAction == ActionDeferCandidate {
		return
	}
	// 硬跳过默认作用于渠道，软延后只有显式指定 channel 才覆盖整个渠道。
	if current.Action == nextAction && ((nextAction == ActionSkipCandidate && current.SkipScope != "key" && scope == "key") ||
		(nextAction == ActionDeferCandidate && current.SkipScope == "channel" && scope != "channel")) {
		return
	}
	current.Action = nextAction
	current.Reason = reason
	if nextAction == ActionSkipCandidate || nextAction == ActionDeferCandidate {
		current.SkipScope = scope
	} else {
		current.SkipScope = ""
	}
	current.Message = msg
	current.StatusCode = status
	current.BindingID = b.Record.ID
	current.ExtensionID = b.Record.ExtensionID
	if b.Extension != nil {
		current.ExtensionVersion = b.Extension.Record.Version
	}
	current.Mode = b.Record.Mode
	current.AlgorithmVersion = algoVer
	current.Fields = fields
}

func (m *Manager) checkRequiredAvailability(ctx context.Context, b *CompiledBinding, route *RouteInfo, hook Hook, reqID int64, verdict *Verdict, algoVer, originalModel string) bool {
	if !b.Record.Required {
		return true
	}
	if b.Extension != nil && b.Extension.Available {
		return true
	}
	reason := "required_extension_unavailable"
	if b.Extension != nil && b.Extension.UnavailableReason != "" {
		reason = b.Extension.UnavailableReason
	}
	action := ActionSkipCandidate
	if b.Record.OnMismatch == "reject_request" {
		action = ActionRejectRequest
	}
	m.recordAudit(ctx, reqID, b, route, hook, action, reason, reason, algoVer, nil, 0, originalModel)
	if m.metrics != nil {
		m.metrics.RecordHookExecution(b.Record.ExtensionID, hook, 0, action, reason, nil, nil)
	}
	if b.Record.Mode != "observe" {
		mergeVerdictPriority(verdict, action, reason, "required extension unavailable", http.StatusServiceUnavailable, b, algoVer, nil, "", nil)
	}
	return false
}

// RunInboundHook 运行入站请求级变换与裁决 Hook（onRequestReceived / onRequestParsed）。
func (m *Manager) RunInboundHook(ctx context.Context, snap *Snapshot, hook Hook, in *HookContextInput, body []byte, patchOpts PatchOptions) (*Verdict, error) {
	verdict := &Verdict{Action: ActionPass, Body: body}
	if m == nil || snap == nil || !snap.HasHook(hook) {
		return verdict, nil
	}
	reqID := parseRequestID(in.RequestID)
	bindings := snap.MatchRequestBindings(0, in.RequestModel, in.APIKeyID)
	if len(bindings) == 0 {
		return verdict, nil
	}

	var mutatedPaths []string
	currentBody := body
	current := in.InboundConversation
	if hook == HookOnRequestParsed {
		current = in.NormalizedConversation
	}
	if current == nil {
		current = conversation.NewSnapshot(in.ClientProtocol, body, stageSource(hook), conversation.AnalyzeOptions{})
	}
	algoVer := current.AlgorithmVersion()
	for _, b := range bindings {
		ae := b.Extension
		if ae == nil || !ae.Available || ae.Compiled == nil || !ae.Compiled.DeclaredHooks[hook] {
			continue
		}
		cfg := b.EffectiveConfig
		inCopy := *in
		if hook == HookOnRequestReceived {
			inCopy.RawInboundBody = currentBody
			inCopy.OriginalConversation = in.InboundConversation
			inCopy.InboundConversation = current
		} else {
			inCopy.NormalizedBody = currentBody
			inCopy.NormalizedConversation = current
		}
		projected := ProjectContext(&inCopy, ae.GrantedPermissions, cfg)
		dec, dur, err := ExecuteHook(ctx, ae.Compiled, hook, projected, ae.GrantedPermissions, m.buildCallbacks(ae, &inCopy))
		if err != nil {
			failAct, block := effectiveFailureAction(b, hook)
			m.recordAudit(ctx, reqID, b, in.Route, hook, failAct, "hook_error", sanitizeReasonCode(err.Error()), algoVer, nil, dur, in.OriginalModel)
			if m.metrics != nil {
				m.metrics.RecordHookExecution(b.Record.ExtensionID, hook, dur, failAct, "hook_error", err, nil)
			}
			if block {
				if failAct == ActionRejectRequest || failAct == ActionStop {
					mergeVerdictPriority(verdict, ActionRejectRequest, "hook_error", "extension hook failed", http.StatusBadGateway, b, algoVer, nil, "", nil)
				} else {
					mergeVerdictPriority(verdict, ActionRejectRequest, "hook_error", "extension hook failed", http.StatusBadGateway, b, algoVer, nil, "", nil)
				}
			}
			continue
		}
		if m.metrics != nil {
			m.metrics.RecordHookExecution(b.Record.ExtensionID, hook, dur, decAction(dec), decReason(dec), nil, decMetrics(dec))
		}
		if dec == nil || dec.Action == ActionPass {
			mergeVerdictMetrics(verdict, decMetrics(dec))
			m.recordAudit(ctx, reqID, b, in.Route, hook, ActionPass, decReason(dec), "", algoVer, decAudit(dec), dur, in.OriginalModel)
			continue
		}
		if b.Record.Mode == "observe" {
			mergeVerdictMetrics(verdict, decMetrics(dec))
			m.recordAudit(ctx, reqID, b, in.Route, hook, dec.Action, dec.Reason, "", algoVer, dec.Audit, dur, in.OriginalModel)
			continue
		}
		switch dec.Action {
		case ActionRejectRequest, ActionStop:
			status := dec.StatusCode
			if status == 0 {
				status = http.StatusForbidden
			}
			m.recordAudit(ctx, reqID, b, in.Route, hook, dec.Action, dec.Reason, "", algoVer, dec.Audit, dur, in.OriginalModel)
			mergeVerdictPriority(verdict, dec.Action, dec.Reason, dec.Message, status, b, algoVer, dec.Audit, "", dec.Metrics)
			return verdict, nil
		case ActionRewriteRequest:
			if !m.checkPatchReplay(&inCopy, hook, b) {
				m.recordAudit(ctx, reqID, b, in.Route, hook, ActionRejectRequest, "patch_replay_blocked", "patch_replay_blocked", algoVer, dec.Audit, dur, in.OriginalModel)
				mergeVerdictPriority(verdict, ActionRejectRequest, "patch_replay_blocked", "extension patch replay blocked", http.StatusConflict, b, algoVer, dec.Audit, "", dec.Metrics)
				return verdict, nil
			}
			if hasPathConflict(mutatedPaths, dec.Patch) {
				m.recordAudit(ctx, reqID, b, in.Route, hook, ActionRejectRequest, "patch_conflict", "patch_conflict", algoVer, dec.Audit, dur, in.OriginalModel)
				mergeVerdictPriority(verdict, ActionRejectRequest, "patch_conflict", "extension patch conflict", http.StatusInternalServerError, b, algoVer, dec.Audit, "", dec.Metrics)
				return verdict, nil
			}
			nextBody, paths, err := ApplyJSONPatch(currentBody, dec.Patch, patchOpts)
			if err != nil {
				m.recordAudit(ctx, reqID, b, in.Route, hook, ActionRejectRequest, "patch_error", sanitizeReasonCode(err.Error()), algoVer, dec.Audit, dur, in.OriginalModel)
				mergeVerdictPriority(verdict, ActionRejectRequest, "patch_error", "extension patch failed", http.StatusBadRequest, b, algoVer, dec.Audit, "", dec.Metrics)
				return verdict, nil
			}
			currentBody = nextBody
			current = conversation.NewSnapshot(in.ClientProtocol, currentBody, stageSource(hook), conversation.AnalyzeOptions{})
			mutatedPaths = append(mutatedPaths, paths...)
			verdict.Body = currentBody
			verdict.BodyModified = true
			mergeVerdictMetrics(verdict, dec.Metrics)
			m.recordAudit(ctx, reqID, b, in.Route, hook, dec.Action, dec.Reason, "", algoVer, dec.Audit, dur, in.OriginalModel)
		}
	}
	return verdict, nil
}

// RunOnSessionResolved 在会话身份解析完成后、路由前执行请求级裁决。
func (m *Manager) RunOnSessionResolved(ctx context.Context, snap *Snapshot, groupID int, in *HookContextInput) *Verdict {
	verdict := &Verdict{Action: ActionPass}
	if m == nil || snap == nil || !snap.HasHook(HookOnSessionResolved) {
		return verdict
	}
	reqID := parseRequestID(in.RequestID)
	bindings := snap.MatchRequestBindings(groupID, in.RequestModel, in.APIKeyID)
	algoVer := in.inboundConversation().AlgorithmVersion()
	for _, b := range bindings {
		ae := b.Extension
		if ae == nil || !ae.Available || ae.Compiled == nil || !ae.Compiled.DeclaredHooks[HookOnSessionResolved] {
			continue
		}
		cfg := b.EffectiveConfig
		projected := ProjectContext(in, ae.GrantedPermissions, cfg)
		dec, dur, err := ExecuteHook(ctx, ae.Compiled, HookOnSessionResolved, projected, ae.GrantedPermissions, m.buildCallbacks(ae, in))
		if err != nil {
			failAct, block := effectiveFailureAction(b, HookOnSessionResolved)
			m.recordAudit(ctx, reqID, b, in.Route, HookOnSessionResolved, failAct, "hook_error", sanitizeReasonCode(err.Error()), algoVer, nil, dur, in.OriginalModel)
			if m.metrics != nil {
				m.metrics.RecordHookExecution(b.Record.ExtensionID, HookOnSessionResolved, dur, failAct, "hook_error", err, nil)
			}
			if block {
				mergeVerdictPriority(verdict, ActionRejectRequest, "hook_error", "extension session hook failed", http.StatusServiceUnavailable, b, algoVer, nil, "", nil)
				return verdict
			}
			continue
		}
		m.recordAudit(ctx, reqID, b, in.Route, HookOnSessionResolved, dec.Action, dec.Reason, "", algoVer, dec.Audit, dur, in.OriginalModel)
		if m.metrics != nil {
			m.metrics.RecordHookExecution(b.Record.ExtensionID, HookOnSessionResolved, dur, dec.Action, dec.Reason, nil, dec.Metrics)
		}
		mergeVerdictMetrics(verdict, dec.Metrics)
		if b.Record.Mode == "observe" || dec.Action == ActionPass {
			continue
		}
		status := dec.StatusCode
		if status == 0 {
			status = http.StatusForbidden
		}
		mergeVerdictPriority(verdict, dec.Action, dec.Reason, dec.Message, status, b, algoVer, dec.Audit, dec.Scope, dec.Metrics)
		return verdict
	}
	return verdict
}

// RunBeforeRoute 在已授权且启用的候选集合内执行过滤与重排。
func (m *Manager) RunBeforeRoute(ctx context.Context, snap *Snapshot, groupID int, in *HookContextInput) (*Verdict, error) {
	verdict := &Verdict{Action: ActionPass}
	if m == nil || snap == nil || !snap.HasHook(HookBeforeRoute) {
		return verdict, nil
	}
	reqID := parseRequestID(in.RequestID)
	bindings := snap.MatchRequestBindings(groupID, in.RequestModel, in.APIKeyID)
	algoVer := in.inboundConversation().AlgorithmVersion()
	allowedIDs := make(map[int]struct{}, len(in.Candidates))
	for _, c := range in.Candidates {
		allowedIDs[c.ChannelID] = struct{}{}
	}
	for _, b := range bindings {
		ae := b.Extension
		if ae == nil || !ae.Available || ae.Compiled == nil || !ae.Compiled.DeclaredHooks[HookBeforeRoute] {
			continue
		}
		cfg := b.EffectiveConfig
		projected := ProjectContext(in, ae.GrantedPermissions, cfg)
		dec, dur, err := ExecuteHook(ctx, ae.Compiled, HookBeforeRoute, projected, ae.GrantedPermissions, m.buildCallbacks(ae, in))
		if err != nil {
			failAct, block := effectiveFailureAction(b, HookBeforeRoute)
			m.recordAudit(ctx, reqID, b, in.Route, HookBeforeRoute, failAct, "hook_error", sanitizeReasonCode(err.Error()), algoVer, nil, dur, in.OriginalModel)
			if m.metrics != nil {
				m.metrics.RecordHookExecution(b.Record.ExtensionID, HookBeforeRoute, dur, failAct, "hook_error", err, nil)
			}
			if block {
				mergeVerdictPriority(verdict, ActionRejectRequest, "hook_error", "extension route hook failed", http.StatusServiceUnavailable, b, algoVer, nil, "", nil)
				return verdict, nil
			}
			continue
		}
		m.recordAudit(ctx, reqID, b, in.Route, HookBeforeRoute, dec.Action, dec.Reason, "", algoVer, dec.Audit, dur, in.OriginalModel)
		if m.metrics != nil {
			m.metrics.RecordHookExecution(b.Record.ExtensionID, HookBeforeRoute, dur, dec.Action, dec.Reason, nil, dec.Metrics)
		}
		mergeVerdictMetrics(verdict, dec.Metrics)
		if b.Record.Mode == "observe" || dec.Action == ActionPass {
			continue
		}
		switch dec.Action {
		case ActionRejectRequest, ActionStop:
			status := dec.StatusCode
			if status == 0 {
				status = http.StatusServiceUnavailable
			}
			mergeVerdictPriority(verdict, dec.Action, dec.Reason, dec.Message, status, b, algoVer, dec.Audit, dec.Scope, dec.Metrics)
			return verdict, nil
		case ActionSkipCandidate:
			for _, id := range dec.SkipChannelIDs {
				if _, ok := allowedIDs[id]; ok && !slices.Contains(verdict.SkipChannelIDs, id) {
					verdict.SkipChannelIDs = append(verdict.SkipChannelIDs, id)
				}
			}
		case ActionRankCandidates:
			// 仅保留原本存在于已授权候选列表中的渠道 ID，不允许注入新渠道。
			var filtered []int
			for _, id := range dec.CandidateOrder {
				if _, ok := allowedIDs[id]; ok && !slices.Contains(filtered, id) {
					filtered = append(filtered, id)
				}
			}
			if len(filtered) > 0 && len(verdict.CandidateOrder) == 0 {
				verdict.CandidateOrder = filtered
			}
		}
	}
	return verdict, nil
}

// RunBeforeCandidate 执行候选预筛与 required 绑定可用性校验。
func (m *Manager) RunBeforeCandidate(ctx context.Context, snap *Snapshot, scope BindingScope, in *HookContextInput) *Verdict {
	verdict := &Verdict{Action: ActionPass}
	if m == nil || snap == nil {
		return verdict
	}
	reqID := parseRequestID(in.RequestID)
	bindings := snap.MatchBindings(scope)
	algoVer := in.inboundConversation().AlgorithmVersion()
	for _, b := range bindings {
		if !m.checkRequiredAvailability(ctx, b, in.Route, HookBeforeCandidate, reqID, verdict, algoVer, in.OriginalModel) {
			continue
		}
		ae := b.Extension
		if snap.DisableExtensions || ae == nil || !ae.Available || ae.Compiled == nil || !ae.Compiled.DeclaredHooks[HookBeforeCandidate] {
			continue
		}
		cfg := b.EffectiveConfig
		projected := ProjectContext(in, ae.GrantedPermissions, cfg)
		dec, dur, err := ExecuteHook(ctx, ae.Compiled, HookBeforeCandidate, projected, ae.GrantedPermissions, m.buildCallbacks(ae, in))
		if err != nil {
			failAct, block := effectiveFailureAction(b, HookBeforeCandidate)
			m.recordAudit(ctx, reqID, b, in.Route, HookBeforeCandidate, failAct, "hook_error", sanitizeReasonCode(err.Error()), algoVer, nil, dur, in.OriginalModel)
			if m.metrics != nil {
				m.metrics.RecordHookExecution(b.Record.ExtensionID, HookBeforeCandidate, dur, failAct, "hook_error", err, nil)
			}
			if block {
				mergeVerdictPriority(verdict, failAct, "hook_error", "extension candidate hook failed", http.StatusServiceUnavailable, b, algoVer, nil, "", nil)
			}
			continue
		}
		m.recordAudit(ctx, reqID, b, in.Route, HookBeforeCandidate, dec.Action, dec.Reason, "", algoVer, dec.Audit, dur, in.OriginalModel)
		if m.metrics != nil {
			m.metrics.RecordHookExecution(b.Record.ExtensionID, HookBeforeCandidate, dur, dec.Action, dec.Reason, nil, dec.Metrics)
		}
		mergeVerdictMetrics(verdict, dec.Metrics)
		if b.Record.Mode == "observe" || dec.Action == ActionPass {
			continue
		}
		mergeVerdictPriority(verdict, dec.Action, dec.Reason, dec.Message, dec.StatusCode, b, algoVer, dec.Audit, dec.Scope, dec.Metrics)
	}
	return verdict
}

func outboundPatchOptions() PatchOptions {
	return PatchOptions{ProtectedPaths: []string{"/model", "/stream"}, RejectRootOp: true}
}

// RunBeforeOutboundTransform 修改本次候选尝试的标准化请求副本。
func (m *Manager) RunBeforeOutboundTransform(ctx context.Context, snap *Snapshot, scope BindingScope, in *HookContextInput, body []byte) *Verdict {
	verdict := &Verdict{Action: ActionPass, Body: body}
	if m == nil || snap == nil || !snap.HasHook(HookBeforeOutboundTransform) {
		return verdict
	}
	reqID := parseRequestID(in.RequestID)
	bindings := snap.MatchBindings(scope)
	currentBody := body
	in.NormalizedConversation = conversation.NewSnapshot(in.ClientProtocol, body, conversation.SourceNormalized, conversation.AnalyzeOptions{})
	algoVer := in.NormalizedConversation.AlgorithmVersion()
	var mutatedPaths []string
	for _, b := range bindings {
		ae := b.Extension
		if ae == nil || !ae.Available || ae.Compiled == nil || !ae.Compiled.DeclaredHooks[HookBeforeOutboundTransform] {
			continue
		}
		cfg := b.EffectiveConfig
		inCopy := *in
		inCopy.NormalizedBody = currentBody
		projected := ProjectContext(&inCopy, ae.GrantedPermissions, cfg)
		dec, dur, err := ExecuteHook(ctx, ae.Compiled, HookBeforeOutboundTransform, projected, ae.GrantedPermissions, m.buildCallbacks(ae, &inCopy))
		if err != nil {
			failAct, block := effectiveFailureAction(b, HookBeforeOutboundTransform)
			m.recordAudit(ctx, reqID, b, in.Route, HookBeforeOutboundTransform, failAct, "hook_error", sanitizeReasonCode(err.Error()), algoVer, nil, dur, in.OriginalModel)
			if m.metrics != nil {
				m.metrics.RecordHookExecution(b.Record.ExtensionID, HookBeforeOutboundTransform, dur, failAct, "hook_error", err, nil)
			}
			if block {
				mergeVerdictPriority(verdict, failAct, "hook_error", "extension transform hook failed", http.StatusServiceUnavailable, b, algoVer, nil, "", nil)
			}
			continue
		}
		if m.metrics != nil {
			m.metrics.RecordHookExecution(b.Record.ExtensionID, HookBeforeOutboundTransform, dur, dec.Action, dec.Reason, nil, dec.Metrics)
		}
		if dec.Action == ActionPass || b.Record.Mode == "observe" {
			mergeVerdictMetrics(verdict, dec.Metrics)
			m.recordAudit(ctx, reqID, b, in.Route, HookBeforeOutboundTransform, dec.Action, dec.Reason, "", algoVer, dec.Audit, dur, in.OriginalModel)
			continue
		}
		if dec.Action == ActionRejectRequest || dec.Action == ActionStop {
			m.recordAudit(ctx, reqID, b, in.Route, HookBeforeOutboundTransform, dec.Action, dec.Reason, "", algoVer, dec.Audit, dur, in.OriginalModel)
			mergeVerdictPriority(verdict, dec.Action, dec.Reason, dec.Message, dec.StatusCode, b, algoVer, dec.Audit, "", dec.Metrics)
			return verdict
		}
		if dec.Action == ActionRewriteRequest {
			if !m.checkPatchReplay(&inCopy, HookBeforeOutboundTransform, b) {
				m.recordAudit(ctx, reqID, b, in.Route, HookBeforeOutboundTransform, ActionSkipCandidate, "patch_replay_blocked", "patch_replay_blocked", algoVer, dec.Audit, dur, in.OriginalModel)
				mergeVerdictPriority(verdict, ActionSkipCandidate, "patch_replay_blocked", "extension patch replay blocked", 0, b, algoVer, dec.Audit, "", dec.Metrics)
				return verdict
			}
			if hasPathConflict(mutatedPaths, dec.Patch) {
				m.recordAudit(ctx, reqID, b, in.Route, HookBeforeOutboundTransform, ActionSkipCandidate, "patch_conflict", "patch_conflict", algoVer, dec.Audit, dur, in.OriginalModel)
				mergeVerdictPriority(verdict, ActionSkipCandidate, "patch_conflict", "extension patch conflict", 0, b, algoVer, dec.Audit, "", dec.Metrics)
				return verdict
			}
			nextBody, paths, err := ApplyJSONPatch(currentBody, dec.Patch, outboundPatchOptions())
			if err != nil {
				m.recordAudit(ctx, reqID, b, in.Route, HookBeforeOutboundTransform, ActionSkipCandidate, "patch_error", sanitizeReasonCode(err.Error()), algoVer, dec.Audit, dur, in.OriginalModel)
				mergeVerdictPriority(verdict, ActionSkipCandidate, "patch_error", "extension patch failed", 0, b, algoVer, dec.Audit, "", dec.Metrics)
				return verdict
			}
			currentBody = nextBody
			in.NormalizedConversation = conversation.NewSnapshot(in.ClientProtocol, currentBody, conversation.SourceNormalized, conversation.AnalyzeOptions{})
			mutatedPaths = append(mutatedPaths, paths...)
			verdict.Body = currentBody
			verdict.BodyModified = true
			mergeVerdictMetrics(verdict, dec.Metrics)
			m.recordAudit(ctx, reqID, b, in.Route, HookBeforeOutboundTransform, dec.Action, dec.Reason, "", algoVer, dec.Audit, dur, in.OriginalModel)
		}
	}
	return verdict
}

// RunOnOutboundRequest 在最终出站请求冻结前应用受控 JSON 补丁和请求头补丁。
func (m *Manager) RunOnOutboundRequest(ctx context.Context, snap *Snapshot, scope BindingScope, in *HookContextInput, body []byte, headers http.Header, isJSON bool) *Verdict {
	verdict := &Verdict{Action: ActionPass, Body: body}
	if m == nil || snap == nil || !snap.HasHook(HookOnOutboundRequest) {
		return verdict
	}
	reqID := parseRequestID(in.RequestID)
	bindings := snap.MatchBindings(scope)
	currentBody := body
	algoVer := in.OutboundConv.AlgorithmVersion()
	var mutatedPaths []string
	var mutatedHeaders []string
	opts := outboundPatchOptions()

	for _, b := range bindings {
		ae := b.Extension
		if ae == nil || !ae.Available || ae.Compiled == nil || !ae.Compiled.DeclaredHooks[HookOnOutboundRequest] {
			continue
		}
		cfg := b.EffectiveConfig
		inCopy := *in
		inCopy.OutboundBody = currentBody
		inCopy.OutboundHeaders = headers
		inCopy.OutboundIsJSON = isJSON
		projected := ProjectContext(&inCopy, ae.GrantedPermissions, cfg)
		dec, dur, err := ExecuteHook(ctx, ae.Compiled, HookOnOutboundRequest, projected, ae.GrantedPermissions, m.buildCallbacks(ae, &inCopy))
		if err != nil {
			failAct, block := effectiveFailureAction(b, HookOnOutboundRequest)
			m.recordAudit(ctx, reqID, b, in.Route, HookOnOutboundRequest, failAct, "hook_error", sanitizeReasonCode(err.Error()), algoVer, nil, dur, in.OriginalModel)
			if m.metrics != nil {
				m.metrics.RecordHookExecution(b.Record.ExtensionID, HookOnOutboundRequest, dur, failAct, "hook_error", err, nil)
			}
			if block {
				mergeVerdictPriority(verdict, failAct, "hook_error", "extension outbound hook failed", http.StatusServiceUnavailable, b, algoVer, nil, "", nil)
			}
			continue
		}
		if m.metrics != nil {
			m.metrics.RecordHookExecution(b.Record.ExtensionID, HookOnOutboundRequest, dur, dec.Action, dec.Reason, nil, dec.Metrics)
		}
		if dec.Action == ActionPass || b.Record.Mode == "observe" {
			mergeVerdictMetrics(verdict, dec.Metrics)
			m.recordAudit(ctx, reqID, b, in.Route, HookOnOutboundRequest, dec.Action, dec.Reason, "", algoVer, dec.Audit, dur, in.OriginalModel)
			continue
		}
		switch dec.Action {
		case ActionSkipCandidate, ActionRejectRequest, ActionStop:
			m.recordAudit(ctx, reqID, b, in.Route, HookOnOutboundRequest, dec.Action, dec.Reason, "", algoVer, dec.Audit, dur, in.OriginalModel)
			mergeVerdictPriority(verdict, dec.Action, dec.Reason, dec.Message, dec.StatusCode, b, algoVer, dec.Audit, dec.Scope, dec.Metrics)
			return verdict
		case ActionRewriteRequest:
			if !m.checkPatchReplay(&inCopy, HookOnOutboundRequest, b) {
				m.recordAudit(ctx, reqID, b, in.Route, HookOnOutboundRequest, ActionSkipCandidate, "patch_replay_blocked", "patch_replay_blocked", algoVer, dec.Audit, dur, in.OriginalModel)
				mergeVerdictPriority(verdict, ActionSkipCandidate, "patch_replay_blocked", "outbound patch replay blocked", 0, b, algoVer, dec.Audit, "", dec.Metrics)
				return verdict
			}
			if len(dec.Patch) > 0 {
				if !isJSON {
					m.recordAudit(ctx, reqID, b, in.Route, HookOnOutboundRequest, ActionSkipCandidate, "non_json_body", "non_json_body", algoVer, dec.Audit, dur, in.OriginalModel)
					mergeVerdictPriority(verdict, ActionSkipCandidate, "non_json_body", "cannot patch non-json outbound body", 0, b, algoVer, dec.Audit, "", dec.Metrics)
					return verdict
				}
				if hasPathConflict(mutatedPaths, dec.Patch) {
					m.recordAudit(ctx, reqID, b, in.Route, HookOnOutboundRequest, ActionSkipCandidate, "patch_conflict", "patch_conflict", algoVer, dec.Audit, dur, in.OriginalModel)
					mergeVerdictPriority(verdict, ActionSkipCandidate, "patch_conflict", "outbound patch conflict", 0, b, algoVer, dec.Audit, "", dec.Metrics)
					return verdict
				}
				nextBody, paths, err := ApplyJSONPatch(currentBody, dec.Patch, opts)
				if err != nil {
					m.recordAudit(ctx, reqID, b, in.Route, HookOnOutboundRequest, ActionSkipCandidate, "patch_error", sanitizeReasonCode(err.Error()), algoVer, dec.Audit, dur, in.OriginalModel)
					mergeVerdictPriority(verdict, ActionSkipCandidate, "patch_error", "outbound patch failed", 0, b, algoVer, dec.Audit, "", dec.Metrics)
					return verdict
				}
				currentBody = nextBody
				in.OutboundConv = conversation.NewSnapshot(in.OutboundProtocol, currentBody, conversation.SourceOutbound, conversation.AnalyzeOptions{})
				mutatedPaths = append(mutatedPaths, paths...)
				verdict.Body = currentBody
				verdict.BodyModified = true
			}
			if len(dec.HeadersPatch) > 0 {
				if hasHeaderConflict(mutatedHeaders, dec.HeadersPatch) {
					m.recordAudit(ctx, reqID, b, in.Route, HookOnOutboundRequest, ActionSkipCandidate, "header_patch_conflict", "header_patch_conflict", algoVer, dec.Audit, dur, in.OriginalModel)
					mergeVerdictPriority(verdict, ActionSkipCandidate, "header_patch_conflict", "outbound header patch conflict", 0, b, algoVer, dec.Audit, "", dec.Metrics)
					return verdict
				}
				hPaths, err := ApplyHeaderPatch(headers, dec.HeadersPatch)
				if err != nil {
					m.recordAudit(ctx, reqID, b, in.Route, HookOnOutboundRequest, ActionSkipCandidate, "header_patch_error", sanitizeReasonCode(err.Error()), algoVer, dec.Audit, dur, in.OriginalModel)
					mergeVerdictPriority(verdict, ActionSkipCandidate, "header_patch_error", "outbound header patch failed", 0, b, algoVer, dec.Audit, "", dec.Metrics)
					return verdict
				}
				mutatedHeaders = append(mutatedHeaders, hPaths...)
				verdict.HeadersModified = true
			}
			mergeVerdictMetrics(verdict, dec.Metrics)
			m.recordAudit(ctx, reqID, b, in.Route, HookOnOutboundRequest, dec.Action, dec.Reason, "", algoVer, dec.Audit, dur, in.OriginalModel)
		case ActionRewriteHeaders:
			if !m.checkPatchReplay(&inCopy, HookOnOutboundRequest, b) {
				m.recordAudit(ctx, reqID, b, in.Route, HookOnOutboundRequest, ActionSkipCandidate, "patch_replay_blocked", "patch_replay_blocked", algoVer, dec.Audit, dur, in.OriginalModel)
				mergeVerdictPriority(verdict, ActionSkipCandidate, "patch_replay_blocked", "outbound header patch replay blocked", 0, b, algoVer, dec.Audit, "", dec.Metrics)
				return verdict
			}
			if hasHeaderConflict(mutatedHeaders, dec.HeadersPatch) {
				m.recordAudit(ctx, reqID, b, in.Route, HookOnOutboundRequest, ActionSkipCandidate, "header_patch_conflict", "header_patch_conflict", algoVer, dec.Audit, dur, in.OriginalModel)
				mergeVerdictPriority(verdict, ActionSkipCandidate, "header_patch_conflict", "outbound header patch conflict", 0, b, algoVer, dec.Audit, "", dec.Metrics)
				return verdict
			}
			hPaths, err := ApplyHeaderPatch(headers, dec.HeadersPatch)
			if err != nil {
				m.recordAudit(ctx, reqID, b, in.Route, HookOnOutboundRequest, ActionSkipCandidate, "header_patch_error", sanitizeReasonCode(err.Error()), algoVer, dec.Audit, dur, in.OriginalModel)
				mergeVerdictPriority(verdict, ActionSkipCandidate, "header_patch_error", "outbound header patch failed", 0, b, algoVer, dec.Audit, "", dec.Metrics)
				return verdict
			}
			mutatedHeaders = append(mutatedHeaders, hPaths...)
			verdict.HeadersModified = true
			mergeVerdictMetrics(verdict, dec.Metrics)
			m.recordAudit(ctx, reqID, b, in.Route, HookOnOutboundRequest, dec.Action, dec.Reason, "", algoVer, dec.Audit, dur, in.OriginalModel)
		}
	}
	return verdict
}

// RunBeforeDispatch 对冻结后的最终出站请求执行只读准入裁决，并返回需原子预留的配额绑定列表。
func (m *Manager) RunBeforeDispatch(ctx context.Context, snap *Snapshot, scope BindingScope, in *HookContextInput) *Verdict {
	verdict := &Verdict{Action: ActionPass}
	if m == nil || snap == nil {
		return verdict
	}
	reqID := parseRequestID(in.RequestID)
	bindings := snap.MatchBindings(scope)
	algoVer := in.OutboundConv.AlgorithmVersion()

	m.evaluateRoutingPoliciesIntoVerdict(ctx, snap, scope, in, verdict)

	for _, b := range bindings {
		if b.Quota != nil {
			if b.Record.Mode == "observe" {
				verdict.ObserveQuotaBindings = append(verdict.ObserveQuotaBindings, b)
			} else if !slices.Contains(verdict.QuotaBindings, b) {
				verdict.QuotaBindings = append(verdict.QuotaBindings, b)
			}
		}
		if !m.checkRequiredAvailability(ctx, b, in.Route, HookBeforeDispatch, reqID, verdict, algoVer, in.OriginalModel) {
			continue
		}
		ae := b.Extension
		if snap.DisableExtensions || ae == nil || !ae.Available || ae.Compiled == nil || !ae.Compiled.DeclaredHooks[HookBeforeDispatch] {
			continue
		}
		cfg := b.EffectiveConfig
		projected := ProjectContext(in, ae.GrantedPermissions, cfg)
		dec, dur, err := ExecuteHook(ctx, ae.Compiled, HookBeforeDispatch, projected, ae.GrantedPermissions, m.buildCallbacks(ae, in))
		if err != nil {
			failAct, block := effectiveFailureAction(b, HookBeforeDispatch)
			m.recordAudit(ctx, reqID, b, in.Route, HookBeforeDispatch, failAct, "hook_error", sanitizeReasonCode(err.Error()), algoVer, nil, dur, in.OriginalModel)
			if m.metrics != nil {
				m.metrics.RecordHookExecution(b.Record.ExtensionID, HookBeforeDispatch, dur, failAct, "hook_error", err, nil)
			}
			if block {
				mergeVerdictPriority(verdict, failAct, "hook_error", "extension dispatch hook failed", http.StatusServiceUnavailable, b, algoVer, nil, "", nil)
			}
			continue
		}
		m.recordAudit(ctx, reqID, b, in.Route, HookBeforeDispatch, dec.Action, dec.Reason, "", algoVer, dec.Audit, dur, in.OriginalModel)
		if m.metrics != nil {
			m.metrics.RecordHookExecution(b.Record.ExtensionID, HookBeforeDispatch, dur, dec.Action, dec.Reason, nil, dec.Metrics)
		}
		mergeVerdictMetrics(verdict, dec.Metrics)
		if b.Record.Mode == "observe" || dec.Action == ActionPass {
			continue
		}
		if dec.Action == ActionReserveQuota {
			verdict.ReserveQuotaRequested = true
			if b.Quota == nil {
				failAct := ActionSkipCandidate
				status := 0
				if b.Record.OnMismatch == "reject_request" && ae.GrantedPermissions.Has(PermRouteReject) {
					failAct = ActionRejectRequest
					status = http.StatusTooManyRequests
				}
				m.recordAudit(ctx, reqID, b, in.Route, HookBeforeDispatch, failAct, "quota_config_missing", "quota_config_missing", algoVer, dec.Audit, dur, in.OriginalModel)
				mergeVerdictPriority(verdict, failAct, "quota_config_missing", "quota configuration is missing for reserve_quota decision", status, b, algoVer, dec.Audit, "", dec.Metrics)
			} else if !slices.Contains(verdict.QuotaBindings, b) {
				verdict.QuotaBindings = append(verdict.QuotaBindings, b)
			}
			continue
		}
		// 绑定配置显式要求 on_mismatch == reject_request 且插件获授 route.reject 权限时，升级为请求级拒绝。
		effectiveAct := dec.Action
		statusCode := dec.StatusCode
		if effectiveAct == ActionSkipCandidate && b.Record.OnMismatch == "reject_request" && ae.GrantedPermissions.Has(PermRouteReject) {
			effectiveAct = ActionRejectRequest
			if statusCode == 0 {
				statusCode = http.StatusTooManyRequests
			}
		}
		mergeVerdictPriority(verdict, effectiveAct, dec.Reason, dec.Message, statusCode, b, algoVer, dec.Audit, dec.Scope, dec.Metrics)
	}
	return verdict
}

// RunNotificationHook 执行只读、默认 fail-open 的结束通知 Hook（onAttemptFinished / onRequestFinished）。
func (m *Manager) RunNotificationHook(ctx context.Context, snap *Snapshot, hook Hook, scope BindingScope, in *HookContextInput) {
	if m == nil || snap == nil || !snap.HasHook(hook) {
		return
	}
	reqID := parseRequestID(in.RequestID)
	var bindings []*CompiledBinding
	if hook == HookOnAttemptFinished {
		bindings = snap.MatchBindings(scope)
	} else {
		bindings = snap.MatchRequestBindings(scope.GroupID, scope.ModelName, scope.APIKeyID)
	}
	notifyCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Duration(DefaultTimeoutMS*4)*time.Millisecond)
	defer cancel()
	for _, b := range bindings {
		ae := b.Extension
		if ae == nil || !ae.Available || ae.Compiled == nil || !ae.Compiled.DeclaredHooks[hook] {
			continue
		}
		cfg := b.EffectiveConfig
		projected := ProjectContext(in, ae.GrantedPermissions, cfg)
		dec, dur, err := ExecuteHook(notifyCtx, ae.Compiled, hook, projected, ae.GrantedPermissions, m.buildCallbacks(ae, in))
		if err != nil {
			m.recordAudit(notifyCtx, reqID, b, in.Route, hook, ActionPass, "hook_error", sanitizeReasonCode(err.Error()), "", nil, dur, in.OriginalModel)
			if m.metrics != nil {
				m.metrics.RecordHookExecution(b.Record.ExtensionID, hook, dur, ActionPass, "hook_error", err, nil)
			}
			continue
		}
		m.recordAudit(notifyCtx, reqID, b, in.Route, hook, ActionPass, decReason(dec), "", "", decAudit(dec), dur, in.OriginalModel)
		if m.metrics != nil {
			m.metrics.RecordHookExecution(b.Record.ExtensionID, hook, dur, ActionPass, decReason(dec), nil, decMetrics(dec))
		}
	}
}

// RunOnOutboundResponse 在采集原始用量、响应 ID 与模型事实后执行受保护的非流响应变换（默认 fail-open）。
func (m *Manager) RunOnOutboundResponse(ctx context.Context, snap *Snapshot, scope BindingScope, in *HookContextInput, body []byte, isJSON bool) *Verdict {
	verdict := &Verdict{Action: ActionPass, Body: body}
	if m == nil || snap == nil || !snap.HasHook(HookOnOutboundResponse) {
		return verdict
	}
	reqID := parseRequestID(in.RequestID)
	bindings := snap.MatchBindings(scope)
	if len(bindings) == 0 {
		return verdict
	}
	currentBody := body
	var mutatedPaths []string
	opts := PatchOptions{
		ProtectedPaths: []string{"/usage", "/usageMetadata", "/message/usage", "/response/usage", "/model", "/id", "/error"},
		RejectRootOp:   true,
	}

	for _, b := range bindings {
		ae := b.Extension
		if ae == nil || !ae.Available || ae.Compiled == nil || !ae.Compiled.DeclaredHooks[HookOnOutboundResponse] {
			continue
		}
		cfg := b.EffectiveConfig
		inCopy := *in
		inCopy.ResponseBody = currentBody
		inCopy.ResponseIsJSON = isJSON
		projected := ProjectContext(&inCopy, ae.GrantedPermissions, cfg)
		dec, dur, err := ExecuteHook(ctx, ae.Compiled, HookOnOutboundResponse, projected, ae.GrantedPermissions, m.buildCallbacks(ae, &inCopy))
		if err != nil {
			m.recordAudit(ctx, reqID, b, in.Route, HookOnOutboundResponse, ActionPass, "hook_error", sanitizeReasonCode(err.Error()), "", nil, dur, in.OriginalModel)
			if m.metrics != nil {
				m.metrics.RecordHookExecution(b.Record.ExtensionID, HookOnOutboundResponse, dur, ActionPass, "hook_error", err, nil)
			}
			continue
		}
		if m.metrics != nil {
			m.metrics.RecordHookExecution(b.Record.ExtensionID, HookOnOutboundResponse, dur, decAction(dec), decReason(dec), nil, decMetrics(dec))
		}
		mergeVerdictMetrics(verdict, decMetrics(dec))
		if dec == nil || dec.Action == ActionPass || b.Record.Mode == "observe" {
			m.recordAudit(ctx, reqID, b, in.Route, HookOnOutboundResponse, decAction(dec), decReason(dec), "", "", decAudit(dec), dur, in.OriginalModel)
			continue
		}
		if dec.Action == ActionRewriteResp {
			if !isJSON {
				m.recordAudit(ctx, reqID, b, in.Route, HookOnOutboundResponse, ActionPass, "non_json_response", "non_json_response", "", dec.Audit, dur, in.OriginalModel)
				continue
			}
			if hasPathConflict(mutatedPaths, dec.Patch) {
				m.recordAudit(ctx, reqID, b, in.Route, HookOnOutboundResponse, ActionPass, "patch_conflict", "patch_conflict", "", dec.Audit, dur, in.OriginalModel)
				continue
			}
			nextBody, paths, err := ApplyJSONPatch(currentBody, dec.Patch, opts)
			if err != nil {
				m.recordAudit(ctx, reqID, b, in.Route, HookOnOutboundResponse, ActionPass, "patch_error", sanitizeReasonCode(err.Error()), "", dec.Audit, dur, in.OriginalModel)
				continue
			}
			currentBody = nextBody
			mutatedPaths = append(mutatedPaths, paths...)
			verdict.Body = currentBody
			verdict.BodyModified = true
			m.recordAudit(ctx, reqID, b, in.Route, HookOnOutboundResponse, dec.Action, dec.Reason, "", "", dec.Audit, dur, in.OriginalModel)
		}
	}
	return verdict
}

// RunOnStreamEvent 在采集原始流用量、模型与错误后逐事件执行受保护变换；终态帧只读审计、禁止改写。
func (m *Manager) RunOnStreamEvent(ctx context.Context, snap *Snapshot, scope BindingScope, in *HookContextInput, eventType string, data []byte, isTerminal bool, index int) *Verdict {
	if m == nil || snap == nil || !snap.HasHook(HookOnStreamEvent) {
		return &Verdict{Action: ActionPass, Body: data}
	}
	if len(data) > MaxStreamEventBytes {
		return &Verdict{Action: ActionPass, Body: data}
	}
	eventCtx, cancel := context.WithTimeout(ctx, StreamEventBudget)
	defer cancel()
	return m.runStreamEvent(eventCtx, snap.MatchBindings(scope), in, eventType, data, isTerminal, index)
}

func (m *Manager) runStreamEvent(ctx context.Context, bindings []*CompiledBinding, in *HookContextInput, eventType string, data []byte, isTerminal bool, index int) *Verdict {
	verdict := &Verdict{Action: ActionPass, Body: data}
	if len(bindings) == 0 || ctx.Err() != nil {
		return verdict
	}
	reqID := parseRequestID(in.RequestID)
	currentData := data
	isTerminal = isTerminal || hasStreamTerminalFact(data)
	var mutatedPaths []string
	opts := PatchOptions{
		ProtectedPaths: []string{"/usage", "/usageMetadata", "/message/usage", "/response/usage", "/error", "/type", "/response/id", "/response/status"},
		RejectRootOp:   true,
		MaxBytes:       MaxStreamEventBytes,
	}

	for _, b := range bindings {
		if ctx.Err() != nil {
			break
		}
		ae := b.Extension
		if ae == nil || !ae.Available || ae.Compiled == nil || !ae.Compiled.DeclaredHooks[HookOnStreamEvent] {
			continue
		}
		cfg := b.EffectiveConfig
		inCopy := *in
		inCopy.StreamEventType = eventType
		inCopy.StreamEventData = currentData
		inCopy.StreamEventIsTerminal = isTerminal
		inCopy.StreamEventIndex = index
		projected := ProjectContext(&inCopy, ae.GrantedPermissions, cfg)
		dec, dur, err := ExecuteHook(ctx, ae.Compiled, HookOnStreamEvent, projected, ae.GrantedPermissions, m.buildCallbacks(ae, &inCopy))
		if err != nil {
			m.recordAuditContext(ctx, reqID, b, in.Route, HookOnStreamEvent, ActionPass, "hook_error", sanitizeReasonCode(err.Error()), "", nil, dur, in.OriginalModel)
			if m.metrics != nil {
				m.metrics.RecordHookExecution(b.Record.ExtensionID, HookOnStreamEvent, dur, ActionPass, "hook_error", err, nil)
			}
			continue
		}
		if m.metrics != nil {
			m.metrics.RecordHookExecution(b.Record.ExtensionID, HookOnStreamEvent, dur, decAction(dec), decReason(dec), nil, decMetrics(dec))
		}
		mergeVerdictMetrics(verdict, decMetrics(dec))
		if dec == nil || dec.Action == ActionPass || b.Record.Mode == "observe" {
			m.recordAuditContext(ctx, reqID, b, in.Route, HookOnStreamEvent, decAction(dec), decReason(dec), "", "", decAudit(dec), dur, in.OriginalModel)
			continue
		}
		if dec.Action == ActionRewriteEvent {
			if isTerminal {
				m.recordAuditContext(ctx, reqID, b, in.Route, HookOnStreamEvent, ActionPass, "terminal_event_protected", "terminal_event_protected", "", dec.Audit, dur, in.OriginalModel)
				continue
			}
			if len(currentData) == 0 || currentData[0] != '{' {
				trimmed := strings.TrimSpace(string(currentData))
				if !strings.HasPrefix(trimmed, "{") {
					m.recordAuditContext(ctx, reqID, b, in.Route, HookOnStreamEvent, ActionPass, "non_json_event", "non_json_event", "", dec.Audit, dur, in.OriginalModel)
					continue
				}
			}
			if hasPathConflict(mutatedPaths, dec.Patch) {
				m.recordAuditContext(ctx, reqID, b, in.Route, HookOnStreamEvent, ActionPass, "patch_conflict", "patch_conflict", "", dec.Audit, dur, in.OriginalModel)
				continue
			}
			nextData, paths, err := ApplyJSONPatch(currentData, dec.Patch, opts)
			if err == nil {
				err = validateStreamFacts(currentData, nextData)
			}
			if err != nil {
				m.recordAuditContext(ctx, reqID, b, in.Route, HookOnStreamEvent, ActionPass, "patch_error", sanitizeReasonCode(err.Error()), "", dec.Audit, dur, in.OriginalModel)
				continue
			}
			if ctx.Err() != nil {
				break
			}
			currentData = nextData
			mutatedPaths = append(mutatedPaths, paths...)
			verdict.Body = currentData
			verdict.BodyModified = true
			m.recordAuditContext(ctx, reqID, b, in.Route, HookOnStreamEvent, dec.Action, dec.Reason, "", "", dec.Audit, dur, in.OriginalModel)
		}
	}
	return verdict
}

// RunOnError 在尝试失败后向扩展征询错误映射或重试建议（默认 fail-open；已提交响应后不再覆盖输出）。
func (m *Manager) RunOnError(ctx context.Context, snap *Snapshot, scope BindingScope, in *HookContextInput) *Verdict {
	verdict := &Verdict{Action: ActionPass}
	if m == nil || snap == nil || !snap.HasHook(HookOnError) {
		return verdict
	}
	reqID := parseRequestID(in.RequestID)
	bindings := snap.MatchBindings(scope)
	for _, b := range bindings {
		ae := b.Extension
		if ae == nil || !ae.Available || ae.Compiled == nil || !ae.Compiled.DeclaredHooks[HookOnError] {
			continue
		}
		cfg := b.EffectiveConfig
		projected := ProjectContext(in, ae.GrantedPermissions, cfg)
		dec, dur, err := ExecuteHook(ctx, ae.Compiled, HookOnError, projected, ae.GrantedPermissions, m.buildCallbacks(ae, in))
		if err != nil {
			m.recordAudit(ctx, reqID, b, in.Route, HookOnError, ActionPass, "hook_error", sanitizeReasonCode(err.Error()), "", nil, dur, in.OriginalModel)
			if m.metrics != nil {
				m.metrics.RecordHookExecution(b.Record.ExtensionID, HookOnError, dur, ActionPass, "hook_error", err, nil)
			}
			continue
		}
		m.recordAudit(ctx, reqID, b, in.Route, HookOnError, decAction(dec), decReason(dec), "", "", decAudit(dec), dur, in.OriginalModel)
		if m.metrics != nil {
			m.metrics.RecordHookExecution(b.Record.ExtensionID, HookOnError, dur, decAction(dec), decReason(dec), nil, decMetrics(dec))
		}
		mergeVerdictMetrics(verdict, decMetrics(dec))
		if dec == nil || b.Record.Mode == "observe" || dec.Action == ActionPass {
			continue
		}
		if dec.Action == ActionRejectRequest || dec.Action == ActionStop {
			if in.ErrorInfo != nil && in.ErrorInfo.ResponseCommitted {
				continue
			}
			mergeVerdictPriority(verdict, dec.Action, dec.Reason, dec.Message, dec.StatusCode, b, "", dec.Audit, "", dec.Metrics)
			return verdict
		}
		if dec.Action == ActionRetry {
			if in.ErrorInfo == nil || !in.ErrorInfo.Retryable {
				continue
			}
			verdict.Action = ActionRetry
			verdict.Reason = dec.Reason
			verdict.ExtensionID = b.Record.ExtensionID
			if b.Extension != nil {
				verdict.ExtensionVersion = b.Extension.Record.Version
			}
			verdict.BindingID = b.Record.ID
			verdict.Mode = b.Record.Mode
			verdict.Fields = dec.Audit
		}
	}
	return verdict
}

// ErrExtensionActionNotFound 表示扩展不存在或未声明指定动作。
var ErrExtensionActionNotFound = fmt.Errorf("extension action not found")

// InvokeAction 通过固定管理路由分发已授权且启用的插件动作函数。
func (m *Manager) InvokeAction(ctx context.Context, extID, actionName string, payload map[string]any) (any, error) {
	if m == nil {
		return nil, fmt.Errorf("extension manager not initialized")
	}
	snap := m.Snapshot()
	if snap == nil || snap.DisableExtensions {
		return nil, fmt.Errorf("extensions are disabled")
	}
	ae := snap.Extensions[extID]
	if ae == nil || !ae.Available || ae.Compiled == nil {
		return nil, fmt.Errorf("%w: %s/%s", ErrExtensionActionNotFound, extID, actionName)
	}
	fnName, ok := ae.Compiled.DeclaredActions[actionName]
	if !ok {
		return nil, fmt.Errorf("%w: %s/%s", ErrExtensionActionNotFound, extID, actionName)
	}
	cfg := ae.InstanceConfig
	input := map[string]any{
		"action":  actionName,
		"payload": DeepCopyMap(payload),
	}
	if ae.GrantedPermissions.Has(PermConfigRead) {
		input["config"] = DeepCopyMap(cfg)
	}
	res, dur, err := ExecuteNamedFunction(ctx, ae.Compiled, "actions", fnName, input, ae.GrantedPermissions, m.buildCallbacks(ae, &HookContextInput{}))
	if err != nil {
		m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("action:"+actionName), ActionPass, "action_error", sanitizeReasonCode(err.Error()), "", nil, dur, "")
		return nil, err
	}
	m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("action:"+actionName), ActionPass, "action_ok", "", "", nil, dur, "")
	return res, nil
}

func decAction(d *Decision) DecisionAction {
	if d == nil || d.Action == "" {
		return ActionPass
	}
	return d.Action
}

func hasPathConflict(mutated []string, ops []JSONPatchOp) bool {
	if len(mutated) == 0 {
		return false
	}
	for _, op := range ops {
		if strings.EqualFold(op.Op, "test") {
			continue
		}
		for _, prev := range mutated {
			if PathsOverlap(prev, op.Path) {
				return true
			}
		}
	}
	return false
}

func hasHeaderConflict(mutated []string, ops []HeaderPatchOp) bool {
	if len(mutated) == 0 {
		return false
	}
	for _, op := range ops {
		canon := http.CanonicalHeaderKey(strings.TrimSpace(op.Name))
		if slices.Contains(mutated, canon) {
			return true
		}
	}
	return false
}

func decReason(d *Decision) string {
	if d == nil {
		return ""
	}
	return d.Reason
}

func decAudit(d *Decision) map[string]any {
	if d == nil {
		return nil
	}
	return d.Audit
}

func decMetrics(d *Decision) map[string]float64 {
	if d == nil {
		return nil
	}
	return d.Metrics
}

// DescribeDecision 构造人类可读的简短跳过说明。
func DescribeDecision(v *Verdict) string {
	if v == nil {
		return "skipped by extension"
	}
	if v.ExtensionID != "" && v.Reason != "" {
		return fmt.Sprintf("extension %s: %s", v.ExtensionID, v.Reason)
	}
	if v.Reason != "" {
		return v.Reason
	}
	return "skipped by extension"
}
