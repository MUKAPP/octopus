package extension

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/bestruirui/octopus/internal/extension/conversation"
	"github.com/bestruirui/octopus/internal/model"
	"gorm.io/gorm"
)

// DryRunQuotaSnapshot 描述离线试运行可选传入的假设账本快照。
// 为 nil 时宿主显式返回 unknown_no_ledger_snapshot，不读写生产账本。
type DryRunQuotaSnapshot struct {
	ChargedCalls  int64 `json:"chargedCalls"`
	ReservedCalls int64 `json:"reservedCalls"`
	MaxCalls      int64 `json:"maxCalls"`
}

// DryRunInput 描述离线试运行的请求快照与目标扩展版本。
type DryRunInput struct {
	ExtensionID        string                      `json:"extension_id"`
	Version            string                      `json:"version,omitempty"`
	CompareVersion     string                      `json:"compare_version,omitempty"`
	Stage              string                      `json:"stage,omitempty"`
	Protocol           string                      `json:"protocol"`
	ClientProtocol     string                      `json:"client_protocol,omitempty"`
	APIKeyID           int                         `json:"api_key_id,omitempty"`
	RequestModel       string                      `json:"request_model,omitempty"`
	ChannelID          int                         `json:"channel_id,omitempty"`
	GroupID            int                         `json:"group_id,omitempty"`
	Headers            map[string]string           `json:"headers,omitempty"`
	Body               string                      `json:"body"`
	Truncated          bool                        `json:"truncated,omitempty"`
	ConfigOverride     map[string]any              `json:"config_override,omitempty"`
	GrantedPermissions []Permission                `json:"granted_permissions,omitempty"`
	ClientProfile      *conversation.ClientProfile `json:"client_profile,omitempty"`
	QuotaSnapshot      *DryRunQuotaSnapshot        `json:"quota_snapshot,omitempty"`
	RecordAudit        bool                        `json:"record_audit,omitempty"`
	RequestID          int64                       `json:"request_id,omitempty"`
	Replay             *RequestReplay              `json:"-"`
}

// RequestReplay 由日志宿主提供，不接受客户端伪造冻结状态或替换协议。
type RequestReplay struct {
	Raw, Parsed, Normalized              string
	BeforeTransform, CandidateNormalized string
	Outbound, OutboundProtocol           string
	OutboundJSON                         bool
	OutboundHeaders                      http.Header
	ClientProtocol, RequestModel         string
	RequestType                          string
	Stream                               bool
}

func (in *DryRunInput) selectReplay(hook Hook) error {
	r := in.Replay
	in.ClientProtocol, in.Protocol = r.ClientProtocol, r.ClientProtocol
	in.RequestModel = cmp.Or(in.RequestModel, r.RequestModel)
	switch hook {
	case HookOnRequestReceived:
		in.Body = r.Raw
	case HookOnRequestParsed:
		in.Body = r.Parsed
	case HookOnSessionResolved, HookBeforeRoute, HookBeforeCandidate:
		in.Body = r.Normalized
	case HookBeforeOutboundTransform:
		in.Body = r.BeforeTransform
	case HookBeforeDispatch:
		if !r.OutboundJSON || r.OutboundProtocol == "" {
			return errors.New("outbound JSON snapshot or protocol unavailable")
		}
		in.Protocol, in.Body = r.OutboundProtocol, r.Outbound
	case HookOnOutboundRequest:
		return errors.New("frozen outbound snapshots only support beforeDispatch; supply a pre-transform body for onOutboundRequest")
	default:
		return fmt.Errorf("request snapshot cannot replay hook %q", hook)
	}
	if in.Body == "" || in.Protocol == "" || !utf8.ValidString(in.Body) {
		return fmt.Errorf("%s snapshot unavailable; supply a complete JSON body", hook)
	}
	return nil
}

// DryRunResult 是离线试运行的结构化输出，不含任何敏感头或真实写操作副作用。
type DryRunResult struct {
	ExtensionID      string                       `json:"extension_id"`
	Version          string                       `json:"version"`
	Stage            string                       `json:"stage"`
	Source           string                       `json:"source"`
	Protocol         string                       `json:"protocol"`
	Session          conversation.SessionIdentity `json:"session"`
	Analysis         conversation.Analysis        `json:"analysis"`
	Decision         *Decision                    `json:"decision"`
	PatchedBody      string                       `json:"patched_body,omitempty"`
	HeadersPatch     []HeaderPatchOp              `json:"headers_patch,omitempty"`
	PatchError       string                       `json:"patch_error,omitempty"`
	QuotaStatus      string                       `json:"quota_status"`
	DurationMS       int64                        `json:"duration_ms"`
	Error            string                       `json:"error,omitempty"`
	Compare          *DryRunResult                `json:"compare,omitempty"`
	CompareFieldDiff []string                     `json:"compare_field_diff,omitempty"`
}

func stageSource(h Hook) string {
	switch h {
	case HookOnRequestReceived:
		return conversation.SourceInbound
	case HookOnRequestParsed, HookOnSessionResolved, HookBeforeRoute, HookBeforeCandidate, HookBeforeOutboundTransform:
		return conversation.SourceNormalized
	default:
		return conversation.SourceOutbound
	}
}

func (m *Manager) loadDryRunTarget(ctx context.Context, extID, version string, requestedPerms []Permission) (*CompiledExtension, PermissionSet, map[string]any, string, error) {
	if strings.TrimSpace(extID) == "" {
		return nil, nil, nil, "", errors.New("extension_id is required")
	}

	var rec model.Extension
	var manifest *Manifest
	var perms PermissionSet
	var instCfg map[string]any
	resolvedVersion := version

	if version == "" {
		if err := m.db.WithContext(ctx).Where("id = ?", extID).First(&rec).Error; err == nil {
			resolvedVersion = rec.Version
			var parsed Manifest
			if err := json.Unmarshal([]byte(rec.ManifestJSON), &parsed); err != nil {
				return nil, nil, nil, "", err
			}
			manifest = &parsed
			var granted []Permission
			if rec.GrantedPermissionsJSON != "" {
				_ = json.Unmarshal([]byte(rec.GrantedPermissionsJSON), &granted)
			}
			perms = NewPermissionSet(granted)
		} else {
			return nil, nil, nil, "", fmt.Errorf("extension %q not found; specify version to dry-run an uninstalled package", extID)
		}
	} else {
		pkg, err := ScanPackageDir(m.dir, extID, version)
		if err != nil {
			return nil, nil, nil, "", err
		}
		manifest = pkg.Manifest
		// 离线试运行允许显式传入预览权限（限定在 manifest 声明内）；未传时沿用已安装版本授权或 manifest 申请集。
		err = m.db.WithContext(ctx).Where("id = ?", extID).First(&rec).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, nil, "", err
		}
		if err == nil && rec.GrantedPermissionsJSON != "" {
			var granted []Permission
			_ = json.Unmarshal([]byte(rec.GrantedPermissionsJSON), &granted)
			perms = NewPermissionSet(granted)
		} else {
			perms = NewPermissionSet(manifest.Permissions)
		}
	}

	if rec.Version == resolvedVersion {
		cfg, err := configObject(rec.ConfigJSON)
		if err != nil {
			return nil, nil, nil, "", err
		}
		instCfg = cfg
	} else {
		var release model.ExtensionRelease
		if err := m.db.WithContext(ctx).Where("extension_id = ? AND version = ?", extID, resolvedVersion).First(&release).Error; err == nil {
			raw := release.EffectiveConfigJSON
			if raw == "" {
				raw = release.ConfigJSON
			}
			cfg, err := configObject(raw)
			if err != nil {
				return nil, nil, nil, "", err
			}
			instCfg = cfg
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, nil, "", err
		}
	}
	if len(requestedPerms) > 0 {
		reqSet := NewPermissionSet(manifest.Permissions)
		custom := NewPermissionSet(requestedPerms)
		for p := range custom {
			if err := ValidatePermission(p); err != nil {
				return nil, nil, nil, "", err
			}
			if !reqSet.Has(p) {
				return nil, nil, nil, "", fmt.Errorf("permission %q was not requested by manifest", p)
			}
		}
		perms = custom
	}

	if manifest.EffectiveRuntimeType() != "javascript" || manifest.Runtime.Entrypoint == "" {
		return nil, nil, nil, "", errors.New("extension has no server javascript entrypoint")
	}
	pkg, err := ScanPackageDir(m.dir, extID, resolvedVersion)
	if err != nil {
		return nil, nil, nil, "", err
	}
	if rec.Version == resolvedVersion && rec.ContentDigest != pkg.ContentDigest {
		return nil, nil, nil, "", fmt.Errorf("package digest mismatch for %s@%s", extID, resolvedVersion)
	}
	compiled, err := CompileJavaScript(pkg.Manifest, pkg.entrypointSource(), pkg.ContentDigest)
	if err != nil {
		return nil, nil, nil, "", err
	}
	return compiled, perms, instCfg, resolvedVersion, nil
}

// DryRun 在完全隔离的只读沙箱中回放历史快照或合成请求，绝不联网、扣额或写 KV/统计。
func (m *Manager) DryRun(ctx context.Context, in DryRunInput) (*DryRunResult, error) {
	if m == nil {
		return nil, errors.New("extension manager is nil")
	}
	hook := Hook(strings.TrimSpace(in.Stage))
	if hook == "" {
		hook = HookBeforeDispatch
	}
	if err := ValidateHook(hook); err != nil {
		return nil, err
	}
	if in.Replay != nil {
		if err := in.selectReplay(hook); err != nil {
			return nil, err
		}
	}

	primary, err := m.runSingleDryRun(ctx, in, in.Version, hook)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.CompareVersion) != "" {
		cmpRes, err := m.runSingleDryRun(ctx, in, strings.TrimSpace(in.CompareVersion), hook)
		if err != nil {
			return nil, fmt.Errorf("compare version %s: %w", in.CompareVersion, err)
		}
		primary.Compare = cmpRes
		primary.CompareFieldDiff = diffDryRunResults(primary, cmpRes)
	}
	return primary, nil
}

func (m *Manager) runSingleDryRun(ctx context.Context, in DryRunInput, version string, hook Hook) (*DryRunResult, error) {
	compiled, perms, instCfg, resolvedVer, err := m.loadDryRunTarget(ctx, in.ExtensionID, version, in.GrantedPermissions)
	if err != nil {
		return nil, err
	}
	return m.runPreparedDryRun(ctx, in, hook, compiled, perms, instCfg, resolvedVer, nil)
}

func (m *Manager) runPreparedDryRun(ctx context.Context, in DryRunInput, hook Hook, compiled *CompiledExtension, perms PermissionSet, instCfg map[string]any, resolvedVer string, trialKV *HostCallbacks) (*DryRunResult, error) {

	headers := make(http.Header, len(in.Headers))
	for k, v := range in.Headers {
		headers.Set(k, v)
	}
	rawBody := []byte(in.Body)
	source := stageSource(hook)
	clientProtocol := cmp.Or(in.ClientProtocol, in.Protocol)
	view := conversation.NewSnapshot(in.Protocol, rawBody, source, conversation.AnalyzeOptions{
		Profile:   in.ClientProfile,
		Truncated: in.Truncated,
	})
	analysis := view.Analysis()
	if in.Truncated {
		// 即使截断前缀恰好是合法 JSON，也不能暴露给脚本或据此推断会话。
		rawBody = nil
	}
	// 试运行使用独立空响应链，不读取也不污染生产 ResponseChain。
	sessionBody, sessionProtocol := rawBody, analysis.Protocol
	if in.Replay != nil && !in.Truncated {
		sessionBody, sessionProtocol = []byte(in.Replay.Raw), clientProtocol
	}
	session := conversation.ResolveIdentity(in.APIKeyID, headers, sessionBody, sessionProtocol, nil)

	cfg, err := compiled.Manifest.effectiveConfig(instCfg, in.ConfigOverride)
	if err != nil {
		return nil, err
	}

	ctxIn := &HookContextInput{
		RequestID:          reqIDStringOrEmpty(in.RequestID),
		APIKeyID:           in.APIKeyID,
		ClientProtocol:     clientProtocol,
		RequestModel:       in.RequestModel,
		RequestType:        "chat",
		InboundHeaders:     headers,
		SessionIDAvailable: session.Available,
		SessionTrusted:     session.Trusted,
		SessionSource:      session.Source,
		SessionRef:         session.Ref,
	}
	if r := in.Replay; r != nil {
		ctxIn.RequestType, ctxIn.Stream = r.RequestType, r.Stream
		switch hook {
		case HookOnRequestReceived:
			// 收到原始请求时，宿主尚未解析出类型和流式模式。
			ctxIn.RequestType, ctxIn.Stream = "", false
		case HookOnRequestParsed:
			// 解析钩子可能改写这两个字段，回放时读取补丁前的标准化值。
			if !in.Truncated && r.Parsed != r.Normalized {
				var parsed struct {
					RequestType string `json:"request_type"`
					Stream      bool   `json:"stream"`
				}
				if err := json.Unmarshal(rawBody, &parsed); err != nil {
					return nil, fmt.Errorf("decode parsed request metadata: %w", err)
				}
				ctxIn.RequestType, ctxIn.Stream = parsed.RequestType, parsed.Stream
			}
		}
	}
	if in.ChannelID > 0 || in.GroupID > 0 {
		ctxIn.Route = &RouteInfo{
			ChannelID: in.ChannelID,
			GroupID:   in.GroupID,
			ModelName: in.RequestModel,
		}
	}
	if hook == HookBeforeRoute && in.ChannelID > 0 {
		ctxIn.Candidates = []CandidateSummary{{ChannelID: in.ChannelID, ModelName: in.RequestModel}}
	}
	if r := in.Replay; r != nil && perms.Has(PermConversationReadInbound) {
		opts := conversation.AnalyzeOptions{Profile: in.ClientProfile}
		if source != conversation.SourceInbound && r.Raw != "" {
			ctxIn.InboundConversation = conversation.NewSnapshot(clientProtocol, []byte(r.Raw), conversation.SourceInbound, opts)
		}
		if source == conversation.SourceOutbound && r.CandidateNormalized != "" {
			ctxIn.NormalizedConversation = conversation.NewSnapshot(clientProtocol, []byte(r.CandidateNormalized), conversation.SourceNormalized, opts)
		}
	}
	switch hook {
	case HookOnOutboundResponse:
		ctxIn.ResponseStatusCode = http.StatusOK
		ctxIn.ResponseHeaders = headers
		ctxIn.ResponseBody = rawBody
		ctxIn.ResponseIsJSON = json.Valid(rawBody)
	case HookOnStreamEvent:
		ctxIn.Stream = true
		ctxIn.StreamEventType = "message"
		ctxIn.StreamEventData = rawBody
		ctxIn.StreamEventIsTerminal = IsStreamEndEvent("", rawBody) || hasStreamTerminalFact(rawBody)
	case HookOnError:
		ctxIn.ErrorInfo = &ErrorSummary{StatusCode: http.StatusBadGateway, Retryable: true}
	case HookOnTaskTick:
		if len(compiled.Manifest.Tasks) > 0 {
			task := compiled.Manifest.Tasks[0]
			ctxIn.TaskInfo = &TaskTickInfo{Name: task.Name, IntervalSeconds: task.IntervalSeconds}
		}
	case HookOnAttemptFinished:
		ctxIn.AttemptResult = &AttemptSummary{Status: "success", UpstreamStatusCode: http.StatusOK}
	case HookOnRequestFinished:
		success := true
		ctxIn.RequestSuccess = &success
	}
	switch source {
	case conversation.SourceInbound:
		ctxIn.RawInboundBody = rawBody
		ctxIn.InboundConversation = view
	case conversation.SourceNormalized:
		ctxIn.NormalizedBody = rawBody
		ctxIn.NormalizedConversation = view
	default:
		ctxIn.OutboundProtocol = analysis.Protocol
		ctxIn.OutboundHeaders = headers
		if in.Replay != nil {
			ctxIn.OutboundHeaders = in.Replay.OutboundHeaders
		}
		ctxIn.OutboundBody = rawBody
		ctxIn.OutboundIsJSON = json.Valid(rawBody)
		ctxIn.OutboundConv = view
	}

	// 默认只读隔离回调，历史试运行不写 KV。
	callbacks := HostCallbacks{
		GetSafeHeader: func(name string) (string, bool) {
			if perms.Has(PermRequestReadHeaders) {
				return GetSafeHeader(headers, name)
			}
			return "", false
		},
		KVGet: func(ctx context.Context, scope, key string) (any, int64, bool, error) {
			return nil, 0, false, nil
		},
	}
	// 仅发布准备提供私有内存 KV；历史试运行继续只读，均不访问生产状态。
	if trialKV != nil {
		callbacks.KVGet = trialKV.KVGet
		callbacks.KVPut = trialKV.KVPut
		callbacks.KVDelete = trialKV.KVDelete
		callbacks.KVCAS = trialKV.KVCAS
	}

	projected := ProjectContext(ctxIn, perms, cfg)
	dec, dur, execErr := ExecuteHook(ctx, compiled, hook, projected, perms, callbacks)

	res := &DryRunResult{
		ExtensionID: in.ExtensionID,
		Version:     resolvedVer,
		Stage:       string(hook),
		Source:      source,
		Protocol:    analysis.Protocol,
		Session:     session,
		Analysis:    analysis,
		Decision:    dec,
		QuotaStatus: evaluateDryRunQuota(in.QuotaSnapshot, session),
		DurationMS:  dur.Milliseconds(),
	}
	if execErr != nil {
		res.Error = execErr.Error()
		res.Decision = &Decision{Action: ActionSkipCandidate, Reason: "hook_error"}
	} else if dec != nil && (dec.Action == ActionRewriteRequest || dec.Action == ActionRewriteResp || dec.Action == ActionRewriteEvent) && len(dec.Patch) > 0 {
		if hook == HookOnStreamEvent {
			res.PatchError = streamPatchBlockReason(rawBody, ctxIn.StreamEventIsTerminal)
		}
		if res.PatchError == "" {
			patched, _, patchErr := applyHookPatch(hook, rawBody, dec.Patch)
			if patchErr != nil {
				res.PatchError = patchErr.Error()
			} else {
				res.PatchedBody = string(patched)
			}
		}
	}
	if execErr == nil && dec != nil && hook == HookOnOutboundRequest && (dec.Action == ActionRewriteRequest || dec.Action == ActionRewriteHeaders) && len(dec.HeadersPatch) > 0 {
		res.HeadersPatch = dec.HeadersPatch
		if _, err := ApplyHeaderPatch(headers.Clone(), dec.HeadersPatch); err != nil {
			res.PatchError = err.Error()
		}
	}

	if in.RecordAudit && m.audit != nil {
		decisionName := ""
		reason := ""
		var auditFields map[string]any
		if res.Decision != nil {
			decisionName = string(res.Decision.Action)
			reason = res.Decision.Reason
			auditFields = res.Decision.Audit
		}
		_ = m.audit.Record(context.WithoutCancel(ctx), model.ExtensionAudit{
			RequestID:        in.RequestID,
			ExtensionID:      in.ExtensionID,
			ExtensionVersion: resolvedVer,
			Hook:             string(hook),
			Mode:             "dry_run",
			Decision:         decisionName,
			Reason:           reason,
			AlgorithmVersion: analysis.AlgorithmVersion,
			FieldsJSON:       EncodeAuditFields(auditFields),
			DurationMS:       dur.Milliseconds(),
			ErrorCode:        sanitizeAuditToken(res.Error, 128),
		})
	}
	return res, nil
}

func evaluateDryRunQuota(snap *DryRunQuotaSnapshot, session conversation.SessionIdentity) string {
	if snap == nil {
		return "unknown_no_ledger_snapshot"
	}
	if !session.Available || !session.Trusted {
		return "unknown_session_identity"
	}
	if snap.MaxCalls <= 0 {
		return "unknown_invalid_max_calls"
	}
	if snap.ChargedCalls+snap.ReservedCalls >= snap.MaxCalls {
		return "limit_reached"
	}
	return "allowed"
}

func diffDryRunResults(a, b *DryRunResult) []string {
	var diffs []string
	var actA, actB, reasonA, reasonB string
	var auditA, auditB map[string]any
	if a.Decision != nil {
		actA, reasonA, auditA = string(a.Decision.Action), a.Decision.Reason, a.Decision.Audit
	}
	if b.Decision != nil {
		actB, reasonB, auditB = string(b.Decision.Action), b.Decision.Reason, b.Decision.Audit
	}
	if actA != actB {
		diffs = append(diffs, fmt.Sprintf("decision.action: %s -> %s", actA, actB))
	}
	if reasonA != reasonB {
		diffs = append(diffs, fmt.Sprintf("decision.reason: %s -> %s", reasonA, reasonB))
	}
	auditKeysMap := make(map[string]struct{}, len(auditA)+len(auditB))
	for k := range auditA {
		auditKeysMap[k] = struct{}{}
	}
	for k := range auditB {
		auditKeysMap[k] = struct{}{}
	}
	if len(auditKeysMap) > 0 {
		auditKeys := make([]string, 0, len(auditKeysMap))
		for k := range auditKeysMap {
			auditKeys = append(auditKeys, k)
		}
		slices.Sort(auditKeys)
		for _, k := range auditKeys {
			va, okA := auditA[k]
			vb, okB := auditB[k]
			if okA != okB || fmt.Sprintf("%v", va) != fmt.Sprintf("%v", vb) {
				diffs = append(diffs, fmt.Sprintf("decision.audit.%s: %v -> %v", k, va, vb))
			}
		}
	}

	if a.Analysis.Available != b.Analysis.Available {
		diffs = append(diffs, fmt.Sprintf("analysis.available: %t -> %t", a.Analysis.Available, b.Analysis.Available))
	}
	if a.Analysis.AlgorithmVersion != b.Analysis.AlgorithmVersion {
		diffs = append(diffs, fmt.Sprintf("analysis.algorithmVersion: %s -> %s", a.Analysis.AlgorithmVersion, b.Analysis.AlgorithmVersion))
	}
	if a.Analysis.UserMessages != b.Analysis.UserMessages {
		diffs = append(diffs, fmt.Sprintf("analysis.userMessages: %d -> %d", a.Analysis.UserMessages, b.Analysis.UserMessages))
	}
	if a.Analysis.AssistantTurns != b.Analysis.AssistantTurns {
		diffs = append(diffs, fmt.Sprintf("analysis.assistantTurns: %d -> %d", a.Analysis.AssistantTurns, b.Analysis.AssistantTurns))
	}
	if a.Analysis.AssistantActionTurns != b.Analysis.AssistantActionTurns {
		diffs = append(diffs, fmt.Sprintf("analysis.assistantActionTurns: %d -> %d", a.Analysis.AssistantActionTurns, b.Analysis.AssistantActionTurns))
	}
	if a.Analysis.MatchedToolCalls != b.Analysis.MatchedToolCalls {
		diffs = append(diffs, fmt.Sprintf("analysis.matchedToolCalls: %d -> %d", a.Analysis.MatchedToolCalls, b.Analysis.MatchedToolCalls))
	}
	if a.Analysis.ReasoningBlocks != b.Analysis.ReasoningBlocks {
		diffs = append(diffs, fmt.Sprintf("analysis.reasoningBlocks: %d -> %d", a.Analysis.ReasoningBlocks, b.Analysis.ReasoningBlocks))
	}
	if formatOptionalInt(a.Analysis.UserInputEstimate) != formatOptionalInt(b.Analysis.UserInputEstimate) {
		diffs = append(diffs, fmt.Sprintf("analysis.userInputEstimate: %s -> %s",
			formatOptionalInt(a.Analysis.UserInputEstimate), formatOptionalInt(b.Analysis.UserInputEstimate)))
	}

	if a.PatchedBody != b.PatchedBody {
		diffs = append(diffs, "patched_body changed")
	}
	if !slices.Equal(a.HeadersPatch, b.HeadersPatch) {
		diffs = append(diffs, "headers_patch changed")
	}
	if a.Error != b.Error {
		diffs = append(diffs, fmt.Sprintf("error: %s -> %s", a.Error, b.Error))
	}
	return diffs
}

func formatOptionalInt(v *int) string {
	if v == nil {
		return "null"
	}
	return fmt.Sprintf("%d", *v)
}
