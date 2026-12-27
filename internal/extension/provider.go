package extension

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"strings"

	"github.com/bestruirui/octopus/internal/model"
)

const (
	ProviderChannelValidate = "channel.validate"
	ProviderModelPriceQuote = "model.price_quote"
	ProviderModelSync       = "core.model.sync"
)

var allKnownProviderPoints = map[string]string{
	ProviderChannelValidate: "builtin:channel.validate",
	ProviderModelPriceQuote: "builtin:model.price_quote",
	ProviderModelSync:       "builtin:core.model.sync",
}

// ProviderInfo 描述一个业务扩展点的默认实现与当前覆盖状态。
type ProviderInfo struct {
	Point                  string              `json:"point"`
	DefaultProvider        string              `json:"default_provider"`
	ActiveExtensionID      string              `json:"active_extension_id,omitempty"`
	ActiveExtensionVersion string              `json:"active_extension_version,omitempty"`
	Overridden             bool                `json:"overridden"`
	Disabled               bool                `json:"disabled"`
	Scoped                 bool                `json:"scoped"`
	Conflict               bool                `json:"conflict"`
	SelectedExtensionID    string              `json:"selected_extension_id"`
	Revision               int64               `json:"revision"`
	Candidates             []ProviderCandidate `json:"candidates"`
}

// ChannelValidateInput 是传递给 channel.validate 提供者的脱敏渠道摘要（不含密钥明文）。
type ChannelValidateInput struct {
	ChannelID      int     `json:"channelId"`
	Name           string  `json:"name"`
	Type           string  `json:"type"`
	Priority       int     `json:"priority"`
	RateMultiplier float64 `json:"rateMultiplier"`
	BaseURLCount   int     `json:"baseUrlCount"`
	ModelCount     int     `json:"modelCount"`
	KeyCount       int     `json:"keyCount"`
	AutoSync       bool    `json:"autoSync"`
	Proxy          bool    `json:"proxy"`
}

// ChannelValidateResult 描述渠道校验提供者的结构化输出。
type ChannelValidateResult struct {
	Valid     bool   `json:"valid"`
	Message   string `json:"message,omitempty"`
	HandledBy string `json:"handled_by,omitempty"`
}

// ModelPriceQuoteInput 是传递给 model.price_quote 提供者的模型报价输入。
type ModelPriceQuoteInput struct {
	ModelName    string         `json:"modelName"`
	DefaultFound bool           `json:"defaultFound"`
	DefaultPrice model.LLMPrice `json:"defaultPrice"`
}

// ModelPriceQuoteResult 描述模型报价提供者的校验后输出。
type ModelPriceQuoteResult struct {
	Price     model.LLMPrice `json:"price"`
	Found     bool           `json:"found"`
	HandledBy string         `json:"handled_by,omitempty"`
}

func (m *Manager) findActiveProvider(snap *Snapshot, point string, scope BindingScope) (*ActiveExtension, string) {
	if snap == nil || snap.DisableExtensions {
		return nil, ""
	}
	selected := snap.ProviderSelections[point].ExtensionID
	if selected == allKnownProviderPoints[point] {
		return nil, ""
	}
	var chosen *activeProvider
	for _, p := range snap.Providers[point] {
		if !p.extension.Available || !p.match.Matches(scope) || (selected != "" && selected != p.extension.Record.ID) {
			continue
		}
		if chosen != nil {
			return nil, "" // 老数据库中的未仲裁冲突也不能静默择一。
		}
		chosen = p
	}
	if chosen == nil {
		return nil, ""
	}
	return chosen.extension, chosen.declaration.Function
}

// ListProviders 返回所有已定义业务扩展点的默认实现及当前生效的扩展覆盖。
func (m *Manager) ListProviders() []ProviderInfo {
	snap := m.Snapshot()
	points := make([]string, 0, len(allKnownProviderPoints))
	for pt := range allKnownProviderPoints {
		points = append(points, pt)
	}
	slices.Sort(points)

	out := make([]ProviderInfo, 0, len(points))
	for _, pt := range points {
		info := ProviderInfo{
			Point:           pt,
			DefaultProvider: allKnownProviderPoints[pt],
			Candidates:      make([]ProviderCandidate, 0),
		}
		if snap != nil {
			selection := snap.ProviderSelections[pt]
			info.SelectedExtensionID, info.Revision = selection.ExtensionID, selection.Revision
			info.Conflict = providerConflict(snap, pt)
			var active []*activeProvider
			for _, p := range snap.Providers[pt] {
				enabled := p.extension.Available && !snap.DisableExtensions &&
					(selection.ExtensionID == p.extension.Record.ID || selection.ExtensionID == "" && !providerHasConflict(snap, pt, p))
				info.Candidates = append(info.Candidates, ProviderCandidate{
					ExtensionID: p.extension.Record.ID, Version: p.extension.Record.Version,
					Scope: p.declaration.Scope, Operation: p.declaration.Operation, Available: p.extension.Available,
					Active: enabled,
				})
				if enabled {
					active = append(active, p)
					info.Scoped = info.Scoped || p.declaration.Scope != "global"
				}
			}
			info.Overridden = len(active) > 0
			info.Disabled = info.Overridden && pt == ProviderModelSync
			if len(active) == 1 {
				info.ActiveExtensionID = active[0].extension.Record.ID
				info.ActiveExtensionVersion = active[0].extension.Record.Version
			}
		}
		out = append(out, info)
	}
	return out
}

func providerAuditBinding(ae *ActiveExtension) *CompiledBinding {
	return &CompiledBinding{
		Record: model.ExtensionBinding{
			ExtensionID: ae.Record.ID,
			Mode:        "enforce",
		},
		Extension: ae,
	}
}

// InvokeChannelValidate 调用当前生效的 channel.validate 业务提供者。
// 无覆盖、运行时异常或返回不符合契约时返回 (nil, nil)，由调用方回退内置默认校验。
func (m *Manager) InvokeChannelValidate(ctx context.Context, in ChannelValidateInput) (*ChannelValidateResult, error) {
	if m == nil {
		return nil, nil
	}
	ae, fnName := m.findActiveProvider(m.Snapshot(), ProviderChannelValidate, BindingScope{ChannelID: in.ChannelID})
	if ae == nil {
		return nil, nil
	}
	cfg := ae.InstanceConfig
	payload := map[string]any{
		"channel": map[string]any{
			"id":             in.ChannelID,
			"name":           in.Name,
			"type":           in.Type,
			"priority":       in.Priority,
			"rateMultiplier": in.RateMultiplier,
			"baseUrlCount":   in.BaseURLCount,
			"modelCount":     in.ModelCount,
			"keyCount":       in.KeyCount,
			"autoSync":       in.AutoSync,
			"proxy":          in.Proxy,
		},
		"config": DeepCopyMap(cfg),
	}
	rawOut, dur, err := ExecuteNamedFunction(ctx, ae.Compiled, "providers", fnName, payload, ae.GrantedPermissions, m.buildCallbacks(ae, &HookContextInput{}))
	if err != nil {
		m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderChannelValidate), ActionPass, "provider_error", sanitizeReasonCode(err.Error()), "", nil, dur)
		return nil, nil
	}
	obj, ok := rawOut.(map[string]any)
	if !ok {
		m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderChannelValidate), ActionPass, "invalid_contract", "invalid_contract", "", nil, dur)
		return nil, nil
	}
	valid, ok := obj["valid"].(bool)
	if !ok {
		m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderChannelValidate), ActionPass, "invalid_contract", "missing_valid", "", nil, dur)
		return nil, nil
	}
	msg := ""
	if s, ok := obj["message"].(string); ok {
		msg = strings.TrimSpace(s)
		if len(msg) > 256 {
			msg = msg[:256]
		}
	}
	action := ActionPass
	reason := "provider_valid"
	if !valid {
		action = ActionRejectRequest
		reason = "provider_rejected"
	}
	m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderChannelValidate), action, reason, "", "", map[string]any{"valid": valid}, dur)
	return &ChannelValidateResult{
		Valid:     valid,
		Message:   msg,
		HandledBy: ae.Record.ID + "@" + ae.Record.Version,
	}, nil
}

func parseNumberFloat(v any) (float64, bool) {
	switch tv := v.(type) {
	case json.Number:
		f, err := tv.Float64()
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	case float64:
		if math.IsNaN(tv) || math.IsInf(tv, 0) {
			return 0, false
		}
		return tv, true
	case int:
		return float64(tv), true
	case int64:
		return float64(tv), true
	default:
		return 0, false
	}
}

// 扩展覆盖基础单价；未提供的字段和既有计价规则沿用默认值，显式零价有效。
func parsePriceQuote(obj map[string]any, in ModelPriceQuoteInput) (model.LLMPrice, bool) {
	price := in.DefaultPrice
	if !in.DefaultFound {
		// 没有可继承的价格时，至少要提供完整的输入、输出单价。
		if obj["input"] == nil || obj["output"] == nil {
			return model.LLMPrice{}, false
		}
		price = model.LLMPrice{}
	}
	hasField := false
	for name, dest := range map[string]*float64{
		"input":      &price.Input,
		"output":     &price.Output,
		"cacheRead":  &price.CacheRead,
		"cacheWrite": &price.CacheWrite,
	} {
		raw, provided := obj[name]
		if !provided {
			continue
		}
		value, ok := parseNumberFloat(raw)
		if !ok {
			return model.LLMPrice{}, false
		}
		*dest = value
		hasField = true
	}
	return price, hasField && price.Validate() == nil
}

// InvokeModelPriceQuote 调用当前生效的 model.price_quote 业务提供者。
// 无覆盖、运行时异常或返回不符合契约/价格校验时返回 (nil, nil)，由调用方保留默认报价。
func (m *Manager) InvokeModelPriceQuote(ctx context.Context, in ModelPriceQuoteInput) (*ModelPriceQuoteResult, error) {
	return m.InvokeModelPriceQuoteWithSnapshot(ctx, m.Snapshot(), in)
}

// InvokeModelPriceQuoteWithSnapshot 只从指定快照选择提供者，空快照表示无扩展覆盖。
func (m *Manager) InvokeModelPriceQuoteWithSnapshot(ctx context.Context, snap *Snapshot, in ModelPriceQuoteInput) (*ModelPriceQuoteResult, error) {
	if m == nil {
		return nil, nil
	}
	ae, fnName := m.findActiveProvider(snap, ProviderModelPriceQuote, BindingScope{ModelName: strings.ToLower(strings.TrimSpace(in.ModelName))})
	if ae == nil {
		return nil, nil
	}
	cfg := ae.InstanceConfig
	payload := map[string]any{
		"modelName":    in.ModelName,
		"defaultFound": in.DefaultFound,
		"defaultPrice": map[string]any{
			"input":      in.DefaultPrice.Input,
			"output":     in.DefaultPrice.Output,
			"cacheRead":  in.DefaultPrice.CacheRead,
			"cacheWrite": in.DefaultPrice.CacheWrite,
		},
		"config": DeepCopyMap(cfg),
	}
	rawOut, dur, err := ExecuteNamedFunction(ctx, ae.Compiled, "providers", fnName, payload, ae.GrantedPermissions, m.buildCallbacks(ae, &HookContextInput{}))
	if err != nil {
		m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderModelPriceQuote), ActionPass, "provider_error", sanitizeReasonCode(err.Error()), "", nil, dur)
		return nil, nil
	}
	obj, ok := rawOut.(map[string]any)
	if !ok {
		m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderModelPriceQuote), ActionPass, "invalid_contract", "invalid_contract", "", nil, dur)
		return nil, nil
	}
	price, valid := parsePriceQuote(obj, in)
	if !valid {
		m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderModelPriceQuote), ActionPass, "invalid_price", "invalid_price", "", nil, dur)
		return nil, nil
	}
	m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderModelPriceQuote), ActionPass, "provider_quoted", "", "", map[string]any{"model": in.ModelName}, dur)
	return &ModelPriceQuoteResult{
		Price:     price,
		Found:     true,
		HandledBy: ae.Record.ID + "@" + ae.Record.Version,
	}, nil
}
