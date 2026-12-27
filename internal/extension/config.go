package extension

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
)

// BindingMatch 描述单条绑定内的组合匹配条件（非空字段取交集）。
type BindingMatch struct {
	ChannelIDs []int    `json:"channel_ids,omitempty"`
	GroupIDs   []int    `json:"group_ids,omitempty"`
	ModelNames []string `json:"model_names,omitempty"`
	APIKeyIDs  []int    `json:"api_key_ids,omitempty"`
}

// BindingScope 表示待匹配请求或候选的维度标识。
type BindingScope struct {
	ChannelID int
	GroupID   int
	ModelName string
	APIKeyID  int
}

// Matches 判断指定作用域是否满足匹配条件。
func (m BindingMatch) Matches(scope BindingScope) bool {
	if len(m.ChannelIDs) > 0 && (scope.ChannelID <= 0 || !slices.Contains(m.ChannelIDs, scope.ChannelID)) {
		return false
	}
	if len(m.GroupIDs) > 0 && (scope.GroupID <= 0 || !slices.Contains(m.GroupIDs, scope.GroupID)) {
		return false
	}
	if len(m.ModelNames) > 0 && (scope.ModelName == "" || !slices.Contains(m.ModelNames, scope.ModelName)) {
		return false
	}
	if len(m.APIKeyIDs) > 0 && (scope.APIKeyID <= 0 || !slices.Contains(m.APIKeyIDs, scope.APIKeyID)) {
		return false
	}
	return true
}

// MatchesRequest 判断绑定是否匹配请求级钩子维度（渠道作用域绑定不参与请求级钩子）。
func (m BindingMatch) MatchesRequest(groupID int, modelName string, apiKeyID int) bool {
	if len(m.ChannelIDs) > 0 {
		return false
	}
	if len(m.GroupIDs) > 0 && (groupID <= 0 || !slices.Contains(m.GroupIDs, groupID)) {
		return false
	}
	if len(m.ModelNames) > 0 && (modelName == "" || !slices.Contains(m.ModelNames, modelName)) {
		return false
	}
	if len(m.APIKeyIDs) > 0 && (apiKeyID <= 0 || !slices.Contains(m.APIKeyIDs, apiKeyID)) {
		return false
	}
	return true
}

// QuotaConfig 描述宿主级原子会话配额参数，由管理员在绑定上配置。
type QuotaConfig struct {
	Scope           string `json:"scope"`
	AccountRef      string `json:"accountRef"`
	MaxCalls        int64  `json:"maxCalls"`
	OnUnknown       string `json:"onUnknown,omitempty"`       // "skip_candidate" | "reject_request"
	LeaseTTLSeconds int    `json:"leaseTTLSeconds,omitempty"` // 默认 300
}

// Validate 校验配额配置合法性。
func (q *QuotaConfig) Validate() error {
	if q == nil {
		return nil
	}
	scope := strings.TrimSpace(q.Scope)
	if scope == "" {
		scope = "upstreamAccount"
		q.Scope = scope
	}
	if len(scope) > 64 {
		return fmt.Errorf("quota.scope exceeds 64 chars")
	}
	if strings.TrimSpace(q.AccountRef) == "" {
		return fmt.Errorf("quota.accountRef is required")
	}
	if len(q.AccountRef) > 120 {
		return fmt.Errorf("quota.accountRef exceeds 120 chars")
	}
	if q.MaxCalls <= 0 {
		return fmt.Errorf("quota.maxCalls must be positive")
	}
	if q.OnUnknown == "" {
		q.OnUnknown = "skip_candidate"
	}
	if q.OnUnknown != "skip_candidate" && q.OnUnknown != "reject_request" {
		return fmt.Errorf("invalid quota.onUnknown: %q", q.OnUnknown)
	}
	if q.LeaseTTLSeconds <= 0 {
		q.LeaseTTLSeconds = 300
	}
	if q.LeaseTTLSeconds > 86400 {
		q.LeaseTTLSeconds = 86400
	}
	return nil
}

// QuotaScopeID 生成稳定的配额归属标识（不随绑定修订或渠道改名改变）。
func (q *QuotaConfig) QuotaScopeID() string {
	return q.Scope + ":" + strings.TrimSpace(q.AccountRef)
}

// DeepCopyMap 深拷贝 JSON 兼容 map，防止运行时修改共享配置。
func DeepCopyMap(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	raw, err := json.Marshal(src)
	if err != nil {
		out := make(map[string]any, len(src))
		maps.Copy(out, src)
		return out
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		out = make(map[string]any, len(src))
		maps.Copy(out, src)
	}
	return out
}

// MergeConfig 按“包默认值 -> 实例配置 -> 单条绑定覆盖”顺序合并配置。
func MergeConfig(manifestDefault, instanceConfig, bindingOverride map[string]any) map[string]any {
	merged := make(map[string]any)
	for _, layer := range []map[string]any{manifestDefault, instanceConfig, bindingOverride} {
		if len(layer) == 0 {
			continue
		}
		for k, v := range DeepCopyMap(layer) {
			merged[k] = v
		}
	}
	return merged
}

func configObject(raw string) (map[string]any, error) {
	if raw == "" {
		return nil, nil
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil || cfg == nil {
		return nil, fmt.Errorf("config must be a JSON object")
	}
	return cfg, nil
}

func (m *Manifest) effectiveConfig(instance, override map[string]any) (map[string]any, error) {
	cfg := MergeConfig(m.Config, instance, override)
	if err := ValidateConfig(m.ConfigSchema, cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (m *Manifest) bindingConfig(instance map[string]any, raw string) (map[string]any, error) {
	override, err := configObject(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid config_override_json: %w", err)
	}
	return m.effectiveConfig(instance, override)
}

// ValidateConfig 校验合并后的轻量 schema，包括顶层数值字段之间的约束。
func ValidateConfig(schema map[string]any, cfg map[string]any) error {
	if len(schema) == 0 {
		return nil
	}
	if reqRaw, ok := schema["required"]; ok {
		if reqList, ok := toStringSlice(reqRaw); ok {
			for _, key := range reqList {
				if _, exists := cfg[key]; !exists {
					return fmt.Errorf("missing required config field %q", key)
				}
			}
		}
	}
	propsRaw, exists := schema["properties"]
	props, ok := propsRaw.(map[string]any)
	if exists && !ok {
		return fmt.Errorf("configSchema.properties must be an object")
	}
	if schema["additionalProperties"] == false {
		for key := range cfg {
			if _, ok := props[key]; !ok {
				return fmt.Errorf("unknown config field %q", key)
			}
		}
	}
	for key, ruleRaw := range props {
		val, exists := cfg[key]
		if !exists {
			continue
		}
		rule, ok := ruleRaw.(map[string]any)
		if !ok {
			continue
		}
		if err := validateConfigField(key, val, rule); err != nil {
			return err
		}
	}
	return validateConstraints(schema, cfg)
}

func validateConstraints(schema, cfg map[string]any) error {
	raw, exists := schema["constraints"]
	if !exists {
		return nil
	}
	rules, ok := raw.([]any)
	if !ok {
		return fmt.Errorf("configSchema.constraints must be an array")
	}
	props, _ := schema["properties"].(map[string]any)
	for i, item := range rules {
		rule, _ := item.(map[string]any)
		left, _ := rule["left"].(string)
		right, _ := rule["right"].(string)
		op, _ := rule["op"].(string)
		if len(rule) != 3 || left == right || (op != "<" && op != "<=" && op != ">" && op != ">=") {
			return fmt.Errorf("invalid configSchema.constraints[%d]", i)
		}
		for _, name := range []string{left, right} {
			field, _ := props[name].(map[string]any)
			if name == "" || (field["type"] != "number" && field["type"] != "integer") {
				return fmt.Errorf("configSchema.constraints[%d] requires a numeric property %q", i, name)
			}
		}
		// 可选字段缺失时不比较；必填性由 required 负责。
		a, hasLeft := toFloat64(cfg[left])
		b, hasRight := toFloat64(cfg[right])
		if !hasLeft || !hasRight {
			continue
		}
		if (op == "<" && a >= b) || (op == "<=" && a > b) || (op == ">" && a <= b) || (op == ">=" && a < b) {
			return fmt.Errorf("config requires %q %s %q", left, op, right)
		}
	}
	return nil
}

func validateConfigField(key string, val any, rule map[string]any) error {
	if expectedType, ok := rule["type"].(string); ok && expectedType != "" {
		switch expectedType {
		case "string":
			if _, ok := val.(string); !ok {
				return fmt.Errorf("config field %q must be string", key)
			}
		case "boolean":
			if _, ok := val.(bool); !ok {
				return fmt.Errorf("config field %q must be boolean", key)
			}
		case "number":
			if _, ok := toFloat64(val); !ok {
				return fmt.Errorf("config field %q must be number", key)
			}
		case "integer":
			f, ok := toFloat64(val)
			if !ok || math.Trunc(f) != f {
				return fmt.Errorf("config field %q must be integer", key)
			}
		case "array":
			if _, ok := val.([]any); !ok {
				return fmt.Errorf("config field %q must be array", key)
			}
		case "object":
			if _, ok := val.(map[string]any); !ok {
				return fmt.Errorf("config field %q must be object", key)
			}
		}
	}
	if f, ok := toFloat64(val); ok {
		for _, minKey := range []string{"min", "minimum"} {
			if bound, ok := toFloat64(rule[minKey]); ok && f < bound {
				return fmt.Errorf("config field %q must be >= %v", key, bound)
			}
		}
		for _, maxKey := range []string{"max", "maximum"} {
			if bound, ok := toFloat64(rule[maxKey]); ok && f > bound {
				return fmt.Errorf("config field %q must be <= %v", key, bound)
			}
		}
	}
	if enumRaw, ok := rule["enum"]; ok {
		if enumSlice, ok := enumRaw.([]any); ok && len(enumSlice) > 0 {
			matched := false
			for _, candidate := range enumSlice {
				if fmt.Sprintf("%v", candidate) == fmt.Sprintf("%v", val) {
					matched = true
					break
				}
			}
			if !matched {
				return fmt.Errorf("config field %q value %v is not in enum", key, val)
			}
		}
	}
	return nil
}

func toFloat64(v any) (float64, bool) {
	switch tv := v.(type) {
	case int:
		return float64(tv), true
	case int64:
		return float64(tv), true
	case int32:
		return float64(tv), true
	case float64:
		if math.IsNaN(tv) || math.IsInf(tv, 0) {
			return 0, false
		}
		return tv, true
	case float32:
		f := float64(tv)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	case json.Number:
		f, err := tv.Float64()
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}

func toStringSlice(v any) ([]string, bool) {
	switch tv := v.(type) {
	case []string:
		return tv, true
	case []any:
		out := make([]string, 0, len(tv))
		for _, item := range tv {
			s, ok := item.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	default:
		return nil, false
	}
}
