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
	ProviderGroupRank       = "group.rank"
	ProviderModelDiscover   = "model.discover"
	ProviderStatsDimension  = "stats.dimension"
	ProviderNotifyDispatch  = "notify.dispatch"
)

var allKnownProviderPoints = map[string]string{
	ProviderChannelValidate: "builtin:channel.validate",
	ProviderModelPriceQuote: "builtin:model.price_quote",
	ProviderModelSync:       "builtin:core.model.sync",
	ProviderGroupRank:       "builtin:group.rank",
	ProviderModelDiscover:   "builtin:model.discover",
	ProviderStatsDimension:  "builtin:stats.dimension",
	ProviderNotifyDispatch:  "builtin:notify.dispatch",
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
	}
	if ae.GrantedPermissions.Has(PermConfigRead) {
		payload["config"] = DeepCopyMap(cfg)
	}
	rawOut, dur, err := ExecuteNamedFunction(ctx, ae.Compiled, "providers", fnName, payload, ae.GrantedPermissions, m.buildCallbacks(ae, &HookContextInput{}))
	if err != nil {
		m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderChannelValidate), ActionPass, "provider_error", sanitizeReasonCode(err.Error()), "", nil, dur, "")
		return nil, nil
	}
	obj, ok := rawOut.(map[string]any)
	if !ok {
		m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderChannelValidate), ActionPass, "invalid_contract", "invalid_contract", "", nil, dur, "")
		return nil, nil
	}
	valid, ok := obj["valid"].(bool)
	if !ok {
		m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderChannelValidate), ActionPass, "invalid_contract", "missing_valid", "", nil, dur, "")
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
	m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderChannelValidate), action, reason, "", "", map[string]any{"valid": valid}, dur, "")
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
	}
	if ae.GrantedPermissions.Has(PermConfigRead) {
		payload["config"] = DeepCopyMap(cfg)
	}
	rawOut, dur, err := ExecuteNamedFunction(ctx, ae.Compiled, "providers", fnName, payload, ae.GrantedPermissions, m.buildCallbacks(ae, &HookContextInput{}))
	if err != nil {
		m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderModelPriceQuote), ActionPass, "provider_error", sanitizeReasonCode(err.Error()), "", nil, dur, "")
		return nil, nil
	}
	obj, ok := rawOut.(map[string]any)
	if !ok {
		m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderModelPriceQuote), ActionPass, "invalid_contract", "invalid_contract", "", nil, dur, "")
		return nil, nil
	}
	price, valid := parsePriceQuote(obj, in)
	if !valid {
		m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderModelPriceQuote), ActionPass, "invalid_price", "invalid_price", "", nil, dur, "")
		return nil, nil
	}
	m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderModelPriceQuote), ActionPass, "provider_quoted", "", "", map[string]any{"model": in.ModelName}, dur, "")
	return &ModelPriceQuoteResult{
		Price:     price,
		Found:     true,
		HandledBy: ae.Record.ID + "@" + ae.Record.Version,
	}, nil
}

// GroupRankInput 是传递给 group.rank 提供者的脱敏分组与候选列表。
type GroupRankInput struct {
	GroupID      int                `json:"groupId"`
	GroupName    string             `json:"groupName"`
	Mode         int                `json:"mode"`
	RequestModel string             `json:"requestModel"`
	Candidates   []CandidateSummary `json:"candidates"`
}

// GroupRankResult 描述 group.rank 提供者返回的受限排序结果（仅允许已有渠道 ID 重排）。
type GroupRankResult struct {
	Order     []int  `json:"order"`
	HandledBy string `json:"handled_by,omitempty"`
}

// InvokeGroupRank 调用当前生效的 group.rank 业务提供者。
func (m *Manager) InvokeGroupRank(ctx context.Context, in GroupRankInput) (*GroupRankResult, error) {
	return m.InvokeGroupRankWithSnapshot(ctx, m.Snapshot(), in)
}

// InvokeGroupRankWithSnapshot 只从请求固定的快照选择排序提供者。
func (m *Manager) InvokeGroupRankWithSnapshot(ctx context.Context, snap *Snapshot, in GroupRankInput) (*GroupRankResult, error) {
	if m == nil {
		return nil, nil
	}
	ae, fnName := m.findActiveProvider(snap, ProviderGroupRank, BindingScope{GroupID: in.GroupID})
	if ae == nil {
		return nil, nil
	}
	cands := make([]map[string]any, len(in.Candidates))
	allowedIDs := make(map[int]struct{}, len(in.Candidates))
	for i, c := range in.Candidates {
		allowedIDs[c.ChannelID] = struct{}{}
		cands[i] = map[string]any{
			"channelId":      c.ChannelID,
			"modelName":      c.ModelName,
			"priority":       c.Priority,
			"weight":         c.Weight,
			"rateMultiplier": c.RateMultiplier,
		}
	}
	payload := map[string]any{
		"groupId":      in.GroupID,
		"groupName":    in.GroupName,
		"mode":         in.Mode,
		"requestModel": in.RequestModel,
		"candidates":   cands,
	}
	if ae.GrantedPermissions.Has(PermConfigRead) {
		payload["config"] = DeepCopyMap(ae.InstanceConfig)
	}
	rawOut, dur, err := ExecuteNamedFunction(ctx, ae.Compiled, "providers", fnName, payload, ae.GrantedPermissions, m.buildCallbacks(ae, &HookContextInput{}))
	if err != nil {
		m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderGroupRank), ActionPass, "provider_error", sanitizeReasonCode(err.Error()), "", nil, dur, "")
		return nil, nil
	}
	obj, ok := rawOut.(map[string]any)
	if !ok {
		m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderGroupRank), ActionPass, "invalid_contract", "invalid_contract", "", nil, dur, "")
		return nil, nil
	}
	rawOrder, ok := obj["order"].([]any)
	if !ok {
		m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderGroupRank), ActionPass, "invalid_contract", "invalid_contract", "", nil, dur, "")
		return nil, nil
	}
	order := make([]int, 0, len(rawOrder))
	seen := make(map[int]bool, len(rawOrder))
	for _, item := range rawOrder {
		f, ok := parseNumberFloat(item)
		if !ok || math.Trunc(f) != f {
			continue
		}
		id := int(f)
		if _, allowed := allowedIDs[id]; allowed && !seen[id] {
			seen[id] = true
			order = append(order, id)
		}
	}
	if len(order) == 0 && len(in.Candidates) > 0 {
		m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderGroupRank), ActionPass, "invalid_contract", "invalid_contract", "", nil, dur, "")
		return nil, nil
	}
	m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderGroupRank), ActionRankCandidates, "provider_ranked", "", "", map[string]any{"count": len(order)}, dur, "")
	return &GroupRankResult{
		Order:     order,
		HandledBy: ae.Record.ID + "@" + ae.Record.Version,
	}, nil
}

// ModelDiscoverInput 是传递给 model.discover 提供者的脱敏渠道摘要（不含密钥）。
type ModelDiscoverInput struct {
	ChannelID      int      `json:"channelId"`
	ChannelName    string   `json:"channelName"`
	ChannelType    string   `json:"channelType"`
	ExistingModels []string `json:"existingModels"`
	FetchedModels  []string `json:"fetchedModels"`
}

// ModelDiscoverResult 描述 model.discover 提供者返回的模型列表结果。
type ModelDiscoverResult struct {
	Models    []string `json:"models"`
	Replace   bool     `json:"replace"`
	HandledBy string   `json:"handled_by,omitempty"`
}

// InvokeModelDiscover 调用当前生效的 model.discover 业务提供者。
func (m *Manager) InvokeModelDiscover(ctx context.Context, in ModelDiscoverInput) (*ModelDiscoverResult, error) {
	if m == nil {
		return nil, nil
	}
	ae, fnName := m.findActiveProvider(m.Snapshot(), ProviderModelDiscover, BindingScope{ChannelID: in.ChannelID})
	if ae == nil {
		return nil, nil
	}
	payload := map[string]any{
		"channelId":      in.ChannelID,
		"channelName":    in.ChannelName,
		"channelType":    in.ChannelType,
		"existingModels": append([]string(nil), in.ExistingModels...),
		"fetchedModels":  append([]string(nil), in.FetchedModels...),
	}
	if ae.GrantedPermissions.Has(PermConfigRead) {
		payload["config"] = DeepCopyMap(ae.InstanceConfig)
	}
	rawOut, dur, err := ExecuteNamedFunction(ctx, ae.Compiled, "providers", fnName, payload, ae.GrantedPermissions, m.buildCallbacks(ae, &HookContextInput{}))
	if err != nil {
		m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderModelDiscover), ActionPass, "provider_error", sanitizeReasonCode(err.Error()), "", nil, dur, "")
		return nil, nil
	}
	obj, ok := rawOut.(map[string]any)
	if !ok {
		m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderModelDiscover), ActionPass, "invalid_contract", "invalid_contract", "", nil, dur, "")
		return nil, nil
	}
	rawModels, ok := obj["models"].([]any)
	if !ok {
		m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderModelDiscover), ActionPass, "invalid_contract", "invalid_contract", "", nil, dur, "")
		return nil, nil
	}
	models := make([]string, 0, len(rawModels))
	seen := make(map[string]bool, len(rawModels))
	for _, item := range rawModels {
		s, ok := item.(string)
		if !ok {
			continue
		}
		trimmed := strings.TrimSpace(s)
		if trimmed == "" || len(trimmed) > 255 || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		models = append(models, trimmed)
	}
	replace, _ := obj["replace"].(bool)
	m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderModelDiscover), ActionPass, "provider_discovered", "", "", map[string]any{"count": len(models)}, dur, "")
	return &ModelDiscoverResult{
		Models:    models,
		Replace:   replace,
		HandledBy: ae.Record.ID + "@" + ae.Record.Version,
	}, nil
}

// StatsDimensionInput 是传递给 stats.dimension 提供者的统计维度上下文。
type StatsDimensionInput struct {
	StartDate          string              `json:"startDate,omitempty"`
	EndDate            string              `json:"endDate,omitempty"`
	ExistingDimensions map[string][]string `json:"existingDimensions,omitempty"`
}

// StatsDimensionDefinition 描述单个扩展自定义统计维度。
type StatsDimensionDefinition struct {
	Name   string   `json:"name"`
	Label  string   `json:"label,omitempty"`
	Values []string `json:"values"`
}

// StatsDimensionResult 描述 stats.dimension 提供者返回的扩展统计维度列表。
type StatsDimensionResult struct {
	Dimensions []StatsDimensionDefinition `json:"dimensions"`
	HandledBy  string                     `json:"handled_by,omitempty"`
}

// InvokeStatsDimension 调用当前生效的 stats.dimension 业务提供者。
func (m *Manager) InvokeStatsDimension(ctx context.Context, in StatsDimensionInput) (*StatsDimensionResult, error) {
	if m == nil {
		return nil, nil
	}
	ae, fnName := m.findActiveProvider(m.Snapshot(), ProviderStatsDimension, BindingScope{})
	if ae == nil {
		return nil, nil
	}
	existingCopy := make(map[string]any, len(in.ExistingDimensions))
	for k, vals := range in.ExistingDimensions {
		existingCopy[k] = append([]string(nil), vals...)
	}
	payload := map[string]any{
		"startDate":          in.StartDate,
		"endDate":            in.EndDate,
		"existingDimensions": existingCopy,
	}
	if ae.GrantedPermissions.Has(PermConfigRead) {
		payload["config"] = DeepCopyMap(ae.InstanceConfig)
	}
	rawOut, dur, err := ExecuteNamedFunction(ctx, ae.Compiled, "providers", fnName, payload, ae.GrantedPermissions, m.buildCallbacks(ae, &HookContextInput{}))
	if err != nil {
		m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderStatsDimension), ActionPass, "provider_error", sanitizeReasonCode(err.Error()), "", nil, dur, "")
		return nil, nil
	}
	obj, ok := rawOut.(map[string]any)
	if !ok {
		m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderStatsDimension), ActionPass, "invalid_contract", "invalid_contract", "", nil, dur, "")
		return nil, nil
	}
	rawDims, ok := obj["dimensions"].([]any)
	if !ok {
		m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderStatsDimension), ActionPass, "invalid_contract", "invalid_contract", "", nil, dur, "")
		return nil, nil
	}
	dims := make([]StatsDimensionDefinition, 0, len(rawDims))
	seenDims := make(map[string]bool, len(rawDims))
	for _, rawDim := range rawDims {
		dimMap, ok := rawDim.(map[string]any)
		if !ok {
			continue
		}
		name, _ := dimMap["name"].(string)
		name = strings.TrimSpace(name)
		if name == "" || len(name) > 64 || !reasonCodePattern.MatchString(name) || seenDims[name] {
			continue
		}
		seenDims[name] = true
		label, _ := dimMap["label"].(string)
		label = strings.TrimSpace(label)
		if len(label) > 128 {
			label = label[:128]
		}
		var vals []string
		if rawVals, ok := dimMap["values"].([]any); ok {
			seenVal := make(map[string]bool, len(rawVals))
			for _, rv := range rawVals {
				if s, ok := rv.(string); ok {
					trimmed := strings.TrimSpace(s)
					if trimmed != "" && len(trimmed) <= 128 && !seenVal[trimmed] {
						seenVal[trimmed] = true
						vals = append(vals, trimmed)
					}
				}
			}
		}
		dims = append(dims, StatsDimensionDefinition{
			Name:   name,
			Label:  label,
			Values: vals,
		})
	}
	m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderStatsDimension), ActionPass, "provider_dimensions", "", "", map[string]any{"count": len(dims)}, dur, "")
	return &StatsDimensionResult{
		Dimensions: dims,
		HandledBy:  ae.Record.ID + "@" + ae.Record.Version,
	}, nil
}

// NotifyDispatchInput 是传递给 notify.dispatch 提供者的脱敏告警上下文（禁止密钥/正文）。
type NotifyDispatchInput struct {
	EventType string         `json:"eventType"`
	Severity  string         `json:"severity"`
	Title     string         `json:"title"`
	Summary   string         `json:"summary"`
	Metadata  map[string]any `json:"metadata,omitempty"`
}

// NotifyDispatchResult 描述 notify.dispatch 提供者返回的投递结果。
type NotifyDispatchResult struct {
	Delivered bool   `json:"delivered"`
	Channel   string `json:"channel,omitempty"`
	HandledBy string `json:"handled_by,omitempty"`
}

// InvokeNotifyDispatch 调用当前生效的 notify.dispatch 业务提供者（fail-open，失败只记审计）。
func (m *Manager) InvokeNotifyDispatch(ctx context.Context, in NotifyDispatchInput) (*NotifyDispatchResult, error) {
	if m == nil {
		return nil, nil
	}
	ae, fnName := m.findActiveProvider(m.Snapshot(), ProviderNotifyDispatch, BindingScope{})
	if ae == nil {
		return nil, nil
	}
	payload := map[string]any{
		"eventType": strings.TrimSpace(in.EventType),
		"severity":  strings.TrimSpace(in.Severity),
		"title":     strings.TrimSpace(in.Title),
		"summary":   strings.TrimSpace(in.Summary),
		"metadata":  sanitizeEventPayload(in.Metadata),
	}
	if ae.GrantedPermissions.Has(PermConfigRead) {
		payload["config"] = DeepCopyMap(ae.InstanceConfig)
	}
	rawOut, dur, err := ExecuteNamedFunction(ctx, ae.Compiled, "providers", fnName, payload, ae.GrantedPermissions, m.buildCallbacks(ae, &HookContextInput{}))
	if err != nil {
		m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderNotifyDispatch), ActionPass, "provider_error", sanitizeReasonCode(err.Error()), "", nil, dur, "")
		return nil, nil
	}
	obj, ok := rawOut.(map[string]any)
	if !ok {
		m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderNotifyDispatch), ActionPass, "invalid_contract", "invalid_contract", "", nil, dur, "")
		return nil, nil
	}
	delivered, ok := obj["delivered"].(bool)
	if !ok {
		m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderNotifyDispatch), ActionPass, "invalid_contract", "invalid_contract", "", nil, dur, "")
		return nil, nil
	}
	ch, _ := obj["channel"].(string)
	ch = strings.TrimSpace(ch)
	if len(ch) > 64 {
		ch = ch[:64]
	}
	m.recordAudit(ctx, 0, providerAuditBinding(ae), nil, Hook("provider:"+ProviderNotifyDispatch), ActionPass, "provider_notified", "", "", map[string]any{"enabled": delivered}, dur, "")
	return &NotifyDispatchResult{
		Delivered: delivered,
		Channel:   ch,
		HandledBy: ae.Record.ID + "@" + ae.Record.Version,
	}, nil
}
