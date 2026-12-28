package extension

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strings"
)

// DecisionAction 是宿主可验证的有限决策集合。
type DecisionAction string

const (
	ActionPass           DecisionAction = "pass"
	ActionSkipCandidate  DecisionAction = "skip_candidate"
	ActionDeferCandidate DecisionAction = "defer_candidate"
	ActionRankCandidates DecisionAction = "rank_candidates"
	ActionReserveQuota   DecisionAction = "reserve_quota"
	ActionRewriteRequest DecisionAction = "rewrite_request"
	ActionRewriteHeaders DecisionAction = "rewrite_headers"
	ActionRewriteResp    DecisionAction = "rewrite_response"
	ActionRewriteEvent   DecisionAction = "rewrite_event"
	ActionRejectRequest  DecisionAction = "reject_request"
	ActionRetry          DecisionAction = "retry"
	ActionStop           DecisionAction = "stop"
)

const (
	maxAuditKeys      = 16
	maxAuditStrLen    = 128
	maxMetricsKeys    = 16
	maxReasonLen      = 96
	maxRejectMsgBytes = 512
)

var reasonCodePattern = regexp.MustCompile(`^[a-zA-Z0-9._:-]{1,96}$`)

// HeaderPatchOp 描述受控的出站 HTTP 头修改指令。
type HeaderPatchOp struct {
	Op    string `json:"op"` // "set" | "remove"
	Name  string `json:"name"`
	Value string `json:"value,omitempty"`
}

// Decision 表示一次 Hook 调用返回的结构化决策。
type Decision struct {
	Action         DecisionAction     `json:"action"`
	Reason         string             `json:"reason,omitempty"`
	Scope          string             `json:"scope,omitempty"`
	Message        string             `json:"message,omitempty"`
	StatusCode     int                `json:"statusCode,omitempty"`
	Patch          []JSONPatchOp      `json:"patch,omitempty"`
	HeadersPatch   []HeaderPatchOp    `json:"headersPatch,omitempty"`
	CandidateOrder []int              `json:"candidateOrder,omitempty"`
	SkipChannelIDs []int              `json:"skipChannelIds,omitempty"`
	Audit          map[string]any     `json:"audit,omitempty"`
	Metrics        map[string]float64 `json:"metrics,omitempty"`
}

// ValidateDecision 检查决策动作、原因码、权限边界，并裁剪审计字段至安全标量集合。
func ValidateDecision(hook Hook, d *Decision, granted PermissionSet) error {
	if d == nil {
		return nil
	}
	if d.Action == "" {
		d.Action = ActionPass
	}
	if !IsActionAllowedForHook(hook, d.Action) {
		return fmt.Errorf("action %q is not allowed in hook %q", d.Action, hook)
	}
	if d.Action != ActionPass {
		reason := strings.TrimSpace(d.Reason)
		if reason == "" {
			return fmt.Errorf("reason is required for action %q", d.Action)
		}
		if len(reason) > maxReasonLen || !reasonCodePattern.MatchString(reason) {
			return fmt.Errorf("invalid reason code %q", truncateReason(reason))
		}
		d.Reason = reason
	} else if d.Reason != "" {
		d.Reason = sanitizeReasonCode(d.Reason)
	}
	d.Scope = strings.TrimSpace(d.Scope)
	if d.Scope != "" {
		if d.Scope != "key" && d.Scope != "channel" {
			return fmt.Errorf("invalid decision scope %q", d.Scope)
		}
		if d.Action != ActionSkipCandidate && d.Action != ActionDeferCandidate {
			return fmt.Errorf("scope %q is only allowed for skip_candidate or defer_candidate", d.Scope)
		}
	}

	switch d.Action {
	case ActionSkipCandidate, ActionDeferCandidate, ActionRankCandidates:
		if !granted.Has(PermRouteFilter) {
			return fmt.Errorf("missing permission %q for action %q", PermRouteFilter, d.Action)
		}
	case ActionRejectRequest, ActionStop:
		if !granted.Has(PermRouteReject) {
			return fmt.Errorf("missing permission %q for action %q", PermRouteReject, d.Action)
		}
		if d.StatusCode != 0 && (d.StatusCode < http.StatusBadRequest || d.StatusCode > 599) {
			return fmt.Errorf("invalid reject statusCode: %d", d.StatusCode)
		}
		if len(d.Message) > maxRejectMsgBytes {
			d.Message = d.Message[:maxRejectMsgBytes]
		}
	case ActionReserveQuota:
		if !granted.Has(PermQuotaReserve) {
			return fmt.Errorf("missing permission %q for action %q", PermQuotaReserve, d.Action)
		}
	case ActionRewriteRequest:
		requiredPerm := rewritePermissionForHook(hook)
		if requiredPerm != "" && !granted.Has(requiredPerm) {
			return fmt.Errorf("missing permission %q for rewrite_request in %q", requiredPerm, hook)
		}
		if len(d.Patch) == 0 && len(d.HeadersPatch) == 0 {
			return fmt.Errorf("rewrite_request requires non-empty patch")
		}
		if len(d.Patch) > MaxPatchOps {
			return fmt.Errorf("patch op count %d exceeds limit %d", len(d.Patch), MaxPatchOps)
		}
		if len(d.HeadersPatch) > 0 && !granted.Has(PermRequestWriteOutboundHdrs) {
			return fmt.Errorf("missing permission %q for headersPatch", PermRequestWriteOutboundHdrs)
		}
	case ActionRewriteHeaders:
		if !granted.Has(PermRequestWriteOutboundHdrs) {
			return fmt.Errorf("missing permission %q for action %q", PermRequestWriteOutboundHdrs, d.Action)
		}
		if len(d.HeadersPatch) == 0 {
			return fmt.Errorf("rewrite_headers requires non-empty headersPatch")
		}
	case ActionRewriteResp:
		if !granted.Has(PermResponseWrite) {
			return fmt.Errorf("missing permission %q for action %q", PermResponseWrite, d.Action)
		}
		if len(d.Patch) == 0 {
			return fmt.Errorf("rewrite_response requires non-empty patch")
		}
		if len(d.Patch) > MaxPatchOps {
			return fmt.Errorf("patch op count %d exceeds limit %d", len(d.Patch), MaxPatchOps)
		}
	case ActionRewriteEvent:
		if !granted.Has(PermStreamWrite) {
			return fmt.Errorf("missing permission %q for action %q", PermStreamWrite, d.Action)
		}
		if len(d.Patch) == 0 {
			return fmt.Errorf("rewrite_event requires non-empty patch")
		}
		if len(d.Patch) > MaxPatchOps {
			return fmt.Errorf("patch op count %d exceeds limit %d", len(d.Patch), MaxPatchOps)
		}
	case ActionRetry:
		// 仅表达重试建议；实际是否重试由宿主根据写入状态与预算裁决。
	}

	d.Audit = SanitizeAuditFields(d.Audit)
	d.Metrics = sanitizeMetrics(d.Metrics)
	return nil
}

func rewritePermissionForHook(h Hook) Permission {
	switch h {
	case HookOnRequestReceived:
		return PermRequestWriteRaw
	case HookOnRequestParsed, HookBeforeOutboundTransform:
		return PermRequestWriteNormalized
	case HookOnOutboundRequest:
		return PermRequestWriteOutbound
	default:
		return ""
	}
}

// SanitizeAuditFields 仅保留数量和长度有界的标量值，防止原文、凭据或嵌套对象进入审计与日志。
func SanitizeAuditFields(raw map[string]any) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	out := make(map[string]any, min(len(raw), maxAuditKeys))
	for k, v := range raw {
		if len(out) >= maxAuditKeys {
			break
		}
		key := strings.TrimSpace(k)
		if key == "" || len(key) > 64 {
			continue
		}
		switch tv := v.(type) {
		case bool:
			out[key] = tv
		case json.Number:
			if i, err := tv.Int64(); err == nil {
				out[key] = i
			} else if f, err := tv.Float64(); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
				out[key] = f
			}
		case int:
			out[key] = tv
		case int64:
			out[key] = tv
		case float64:
			if !math.IsNaN(tv) && !math.IsInf(tv, 0) {
				out[key] = tv
			}
		case string:
			if len(tv) > maxAuditStrLen {
				tv = tv[:maxAuditStrLen]
			}
			out[key] = tv
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func sanitizeMetrics(raw map[string]float64) map[string]float64 {
	if len(raw) == 0 {
		return nil
	}
	out := make(map[string]float64, min(len(raw), maxMetricsKeys))
	for k, v := range raw {
		if len(out) >= maxMetricsKeys {
			break
		}
		if k == "" || len(k) > 64 || math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		out[k] = v
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func sanitizeReasonCode(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) > maxReasonLen {
		s = s[:maxReasonLen]
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == ':' || c == '-' {
			b.WriteByte(c)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "unknown"
	}
	return b.String()
}

func truncateReason(s string) string {
	if len(s) <= 64 {
		return s
	}
	return s[:64] + "..."
}
