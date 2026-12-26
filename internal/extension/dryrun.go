package extension

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/bestruirui/octopus/internal/extension/conversation"
	"github.com/bestruirui/octopus/internal/model"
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
		return "inbound"
	case HookOnRequestParsed, HookOnSessionResolved, HookBeforeRoute, HookBeforeCandidate, HookBeforeOutboundTransform:
		return "normalized"
	default:
		return "outbound"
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
			if rec.ConfigJSON != "" {
				_ = json.Unmarshal([]byte(rec.ConfigJSON), &instCfg)
			}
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
		if len(requestedPerms) > 0 {
			perms = NewPermissionSet(requestedPerms)
		} else if err := m.db.WithContext(ctx).Where("id = ?", extID).First(&rec).Error; err == nil && rec.GrantedPermissionsJSON != "" {
			var granted []Permission
			_ = json.Unmarshal([]byte(rec.GrantedPermissionsJSON), &granted)
			perms = NewPermissionSet(granted)
		} else {
			perms = NewPermissionSet(manifest.Permissions)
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
	src, err := ReadPackageEntrypoint(m.dir, extID, resolvedVersion, manifest.Runtime.Entrypoint)
	if err != nil {
		return nil, nil, nil, "", err
	}
	pkg, err := ScanPackageDir(m.dir, extID, resolvedVersion)
	if err != nil {
		return nil, nil, nil, "", err
	}
	compiled, err := CompileJavaScript(manifest, src, pkg.ContentDigest)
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

	headers := make(http.Header, len(in.Headers))
	for k, v := range in.Headers {
		headers.Set(k, v)
	}
	rawBody := []byte(in.Body)
	source := stageSource(hook)
	analysis := conversation.Analyze(in.Protocol, rawBody, source, conversation.AnalyzeOptions{
		Profile:   in.ClientProfile,
		Truncated: in.Truncated,
	})
	// 试运行使用独立空响应链，不读取也不污染生产 ResponseChain。
	session := conversation.ResolveIdentity(in.APIKeyID, headers, rawBody, in.Protocol, nil)

	cfg := MergeConfig(compiled.Manifest.Config, instCfg, in.ConfigOverride)
	if compiled.Manifest.ConfigSchema != nil {
		if err := ValidateConfig(compiled.Manifest.ConfigSchema, cfg); err != nil {
			return nil, err
		}
	}

	ctxIn := &HookContextInput{
		RequestID:          reqIDStringOrEmpty(in.RequestID),
		APIKeyID:           in.APIKeyID,
		ClientProtocol:     in.Protocol,
		RequestModel:       in.RequestModel,
		RequestType:        "chat",
		InboundHeaders:     headers,
		SessionIDAvailable: session.Available,
		SessionTrusted:     session.Trusted,
		SessionSource:      session.Source,
		SessionRef:         session.Ref,
	}
	if in.ChannelID > 0 || in.GroupID > 0 {
		ctxIn.Route = &RouteInfo{
			ChannelID: in.ChannelID,
			GroupID:   in.GroupID,
			ModelName: in.RequestModel,
		}
	}
	switch source {
	case "inbound":
		ctxIn.RawInboundBody = rawBody
		ctxIn.InboundConversation = analysis.ToMap()
	case "normalized":
		ctxIn.NormalizedBody = rawBody
		ctxIn.InboundConversation = analysis.ToMap()
	default:
		ctxIn.OutboundProtocol = in.Protocol
		ctxIn.OutboundHeaders = headers
		ctxIn.OutboundBody = rawBody
		ctxIn.OutboundIsJSON = json.Valid(rawBody)
		ctxIn.OutboundConv = analysis.ToMap()
	}

	// 只读隔离回调：禁止任何 KV 写入，确保离线试运行无副作用。
	readOnlyCallbacks := HostCallbacks{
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

	projected := ProjectContext(ctxIn, perms, cfg)
	dec, dur, execErr := ExecuteHook(ctx, compiled, hook, projected, perms, readOnlyCallbacks)

	res := &DryRunResult{
		ExtensionID: in.ExtensionID,
		Version:     resolvedVer,
		Stage:       string(hook),
		Source:      source,
		Protocol:    in.Protocol,
		Session:     session,
		Analysis:    analysis,
		Decision:    dec,
		QuotaStatus: evaluateDryRunQuota(in.QuotaSnapshot, session),
		DurationMS:  dur.Milliseconds(),
	}
	if execErr != nil {
		res.Error = execErr.Error()
		res.Decision = &Decision{Action: ActionSkipCandidate, Reason: "hook_error"}
	} else if dec != nil && len(dec.Patch) > 0 && json.Valid(rawBody) {
		opts := PatchOptions{RejectRootOp: true}
		if hook == HookOnOutboundRequest {
			opts.ProtectedPaths = []string{"/model", "/stream"}
		}
		patched, _, patchErr := ApplyJSONPatch(rawBody, dec.Patch, opts)
		if patchErr != nil {
			res.PatchError = patchErr.Error()
		} else {
			res.PatchedBody = string(patched)
		}
	}
	if dec != nil && len(dec.HeadersPatch) > 0 {
		res.HeadersPatch = dec.HeadersPatch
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
	if a.Decision != nil {
		actA, reasonA = string(a.Decision.Action), a.Decision.Reason
	}
	if b.Decision != nil {
		actB, reasonB = string(b.Decision.Action), b.Decision.Reason
	}
	if actA != actB {
		diffs = append(diffs, fmt.Sprintf("decision.action: %s -> %s", actA, actB))
	}
	if reasonA != reasonB {
		diffs = append(diffs, fmt.Sprintf("decision.reason: %s -> %s", reasonA, reasonB))
	}
	if a.PatchedBody != b.PatchedBody {
		diffs = append(diffs, "patched_body changed")
	}
	if a.Error != b.Error {
		diffs = append(diffs, fmt.Sprintf("error: %s -> %s", a.Error, b.Error))
	}
	return diffs
}
