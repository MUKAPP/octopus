package conversation

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
)

const (
	SourceInbound    = "inbound"
	SourceNormalized = "normalized"
	SourceOutbound   = "outbound"
)

// Analysis 描述单份入站、标准化或最终出站请求的对话结构统计结果。
type Analysis struct {
	Available         bool   `json:"available"`
	UnavailableReason string `json:"unavailableReason,omitempty"`

	ItemCount         int  `json:"itemCount"`
	MessageCount      int  `json:"messageCount"`
	UserMessages      int  `json:"userMessages"`
	UserInputEstimate *int `json:"userInputEstimate"`
	AssistantMessages int  `json:"assistantMessages"`
	DeveloperMessages int  `json:"developerMessages"`
	SystemMessages    int  `json:"systemMessages"`

	AssistantTurns       int `json:"assistantTurns"`
	AssistantActionTurns int `json:"assistantActionTurns"`

	ToolCalls        int  `json:"toolCalls"`
	ToolResults      int  `json:"toolResults"`
	MatchedToolCalls int  `json:"matchedToolCalls"`
	ToolCallGroups   int  `json:"toolCallGroups"`
	HasToolCalls     bool `json:"hasToolCalls"`

	ReasoningBlocks int  `json:"reasoningBlocks"`
	HasImages       bool `json:"hasImages"`
	HasHistory      bool `json:"hasHistory"`
	EstimatedTokens int  `json:"estimatedTokens"`

	Protocol         string `json:"protocol"`
	Source           string `json:"source"`
	AlgorithmVersion string `json:"algorithmVersion"`
}

// ToMap 将 Analysis 转为适合注入 JS 上下文的 JSON 风格 map（保留 null 的 userInputEstimate）。
func (a Analysis) ToMap() map[string]any {
	var userEst any
	if a.UserInputEstimate != nil {
		userEst = *a.UserInputEstimate
	}
	out := map[string]any{
		"available":            a.Available,
		"itemCount":            a.ItemCount,
		"messageCount":         a.MessageCount,
		"userMessages":         a.UserMessages,
		"userInputEstimate":    userEst,
		"assistantMessages":    a.AssistantMessages,
		"developerMessages":    a.DeveloperMessages,
		"systemMessages":       a.SystemMessages,
		"assistantTurns":       a.AssistantTurns,
		"assistantActionTurns": a.AssistantActionTurns,
		"toolCalls":            a.ToolCalls,
		"toolResults":          a.ToolResults,
		"matchedToolCalls":     a.MatchedToolCalls,
		"toolCallGroups":       a.ToolCallGroups,
		"hasToolCalls":         a.HasToolCalls,
		"reasoningBlocks":      a.ReasoningBlocks,
		"hasImages":            a.HasImages,
		"hasHistory":           a.HasHistory,
		"estimatedTokens":      a.EstimatedTokens,
		"protocol":             a.Protocol,
		"source":               a.Source,
		"algorithmVersion":     a.AlgorithmVersion,
	}
	if a.UnavailableReason != "" {
		out["unavailableReason"] = a.UnavailableReason
	}
	return out
}

// ClientProfile 描述可选的客户端自动注入文本识别配置（仅按完整结构匹配，不按子串误删用户文本）。
type ClientProfile struct {
	ExactAutoUserTexts  []string `json:"exactAutoUserTexts,omitempty"`
	AutoUserWrapperTags []string `json:"autoUserWrapperTags,omitempty"`
	TrustedSourceKeys   []string `json:"trustedSourceKeys,omitempty"`
}

var defaultClientProfile atomic.Pointer[ClientProfile]

func cloneClientProfile(p *ClientProfile) *ClientProfile {
	if p == nil {
		return nil
	}
	return &ClientProfile{
		ExactAutoUserTexts:  append([]string(nil), p.ExactAutoUserTexts...),
		AutoUserWrapperTags: append([]string(nil), p.AutoUserWrapperTags...),
		TrustedSourceKeys:   append([]string(nil), p.TrustedSourceKeys...),
	}
}

// BuiltInClientProfile 返回内置默认客户端分析配置。
func BuiltInClientProfile() *ClientProfile {
	return &ClientProfile{
		ExactAutoUserTexts: []string{
			"[The exchange between these two assistant turns was compressed.]",
		},
		AutoUserWrapperTags: []string{
			"user_rules",
			"environment_context",
			"skills",
			"system-reminder",
			"additional_metadata",
			"user_information",
			"workspace_context",
		},
		TrustedSourceKeys: []string{
			"source",
			"origin",
		},
	}
}

// SetDefaultClientProfile 并发安全地更新默认客户端分析配置；传入 nil 恢复内置默认集合。
func SetDefaultClientProfile(p *ClientProfile) {
	if p == nil {
		defaultClientProfile.Store(nil)
		return
	}
	defaultClientProfile.Store(cloneClientProfile(p))
}

// GetDefaultClientProfile 返回当前有效默认客户端分析配置的副本。
func GetDefaultClientProfile() *ClientProfile {
	return DefaultClientProfile()
}

// DefaultClientProfile 返回默认客户端分析配置，覆盖已验证的压缩分隔消息和常见完整 XML 包装块。
func DefaultClientProfile() *ClientProfile {
	if custom := defaultClientProfile.Load(); custom != nil {
		return cloneClientProfile(custom)
	}
	return BuiltInClientProfile()
}

// AnalyzeOptions 控制分析器的截断标记与可选客户端配置。
type AnalyzeOptions struct {
	Profile   *ClientProfile
	Truncated bool
	NonJSON   bool
}

func unavailableAnalysis(source, algoVer, reason string) Analysis {
	return Analysis{
		Available:         false,
		UnavailableReason: reason,
		Source:            source,
		AlgorithmVersion:  algoVer,
	}
}

// Snapshot 绑定一次不可变正文；多个授权 Hook 共享统计，补丁产生新快照。
type Snapshot struct {
	protocol string
	analyze  func() Analysis
}

func NewSnapshot(protocol string, rawBody []byte, source string, opts AnalyzeOptions) *Snapshot {
	proto := analysisProtocol(protocol, source)
	return &Snapshot{protocol: proto, analyze: sync.OnceValue(func() Analysis {
		return Analyze(proto, rawBody, source, opts)
	})}
}

// NewNormalizedSnapshot 延迟序列化已去除原文和二进制字段的标准请求。
func NewNormalizedSnapshot(request any) *Snapshot {
	return &Snapshot{protocol: SourceNormalized, analyze: sync.OnceValue(func() Analysis {
		body, err := json.Marshal(request)
		if err != nil {
			a := unavailableAnalysis(SourceNormalized, algorithmVersionForProtocol(SourceNormalized), "marshal_error")
			a.Protocol = SourceNormalized
			return a
		}
		return Analyze(SourceNormalized, body, SourceNormalized, AnalyzeOptions{})
	})}
}

func (s *Snapshot) Analysis() Analysis { return s.analyze() }

// AlgorithmVersion 读取审计元信息不触发正文解析。
func (s *Snapshot) AlgorithmVersion() string {
	if s == nil {
		return ""
	}
	return algorithmVersionForProtocol(s.protocol)
}

func analysisProtocol(protocol, source string) string {
	if source == SourceNormalized {
		return SourceNormalized
	}
	return strings.ToLower(strings.TrimSpace(protocol))
}

// Analyze 按协议分发对话结构分析，不把 Responses 阈值或算法隐式套用到其他协议。
func Analyze(protocol string, rawBody []byte, source string, opts AnalyzeOptions) Analysis {
	if source == "" {
		source = SourceOutbound
	}
	proto := analysisProtocol(protocol, source)
	a := analyze(proto, rawBody, source, opts)
	a.Protocol = proto
	return a
}

func analyze(proto string, rawBody []byte, source string, opts AnalyzeOptions) Analysis {
	algoVer := algorithmVersionForProtocol(proto)
	if opts.Truncated {
		return unavailableAnalysis(source, algoVer, "truncated_body")
	}
	if opts.NonJSON {
		return unavailableAnalysis(source, algoVer, "non_json_body")
	}
	if len(bytes.TrimSpace(rawBody)) == 0 {
		return unavailableAnalysis(source, algoVer, "empty_body")
	}
	profile := opts.Profile
	if profile == nil {
		profile = DefaultClientProfile()
	}

	switch proto {
	case "openai/responses", "openai/responses_compact":
		return analyzeResponses(rawBody, source, algoVer, profile)
	case "openai/chat_completions", "doubao", SourceNormalized:
		return analyzeChatCompletions(rawBody, source, algoVer, profile)
	case "anthropic/messages":
		return analyzeAnthropicMessages(rawBody, source, algoVer, profile)
	default:
		return unavailableAnalysis(source, algoVer, "unsupported_protocol")
	}
}

func algorithmVersionForProtocol(proto string) string {
	switch proto {
	case "openai/responses", "openai/responses_compact":
		return "responses-v1"
	case "openai/chat_completions", "doubao":
		return "chat-v1"
	case "anthropic/messages":
		return "anthropic-v1"
	case SourceNormalized:
		return "normalized-v1"
	default:
		return "unknown"
	}
}

func decodeJSONObject(raw []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	return doc, nil
}

func stringField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if s, ok := m[key].(string); ok {
		return s
	}
	return ""
}

func isWrappedByTag(text string, tag string) bool {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "<"+tag) || !strings.HasSuffix(trimmed, "</"+tag+">") {
		return false
	}
	afterName := trimmed[len(tag)+1:]
	if len(afterName) == 0 {
		return false
	}
	first := afterName[0]
	if first != '>' && first != ' ' && first != '\t' && first != '\n' && first != '\r' {
		return false
	}
	closeIdx := strings.IndexByte(afterName, '>')
	if closeIdx < 0 {
		return false
	}
	// 确认外层标签是整条消息的完整包裹，防止两个独立同标签块中间夹杂真实用户输入。
	openPattern := regexp.MustCompile(`<` + regexp.QuoteMeta(tag) + `(?:\s|>)`)
	closeTag := "</" + tag + ">"
	depth := 1
	pos := len(tag) + 1 + closeIdx + 1
	for pos < len(trimmed) && depth > 0 {
		nextOpen := openPattern.FindStringIndex(trimmed[pos:])
		nextClose := strings.Index(trimmed[pos:], closeTag)
		if nextClose < 0 {
			return false
		}
		if nextOpen != nil && nextOpen[0] < nextClose {
			depth++
			pos += nextOpen[1]
			continue
		}
		depth--
		pos += nextClose + len(closeTag)
	}
	return depth == 0 && strings.TrimSpace(trimmed[pos:]) == ""
}

// classifyUserMessageText 判断单条 user 消息是否计为可识别人类输入。
// 返回 (isHuman, known)；存在未知语义内容或无法判定时 known=false，避免误放行。
func classifyUserMessageText(text string, hasImages bool, metadata map[string]any, profile *ClientProfile) (bool, bool) {
	if profile != nil && metadata != nil {
		for _, k := range profile.TrustedSourceKeys {
			if src := strings.ToLower(strings.TrimSpace(stringField(metadata, k))); src != "" {
				switch src {
				case "user", "human":
					return true, true
				case "system", "auto", "injected", "compression_separator", "tool", "environment":
					return false, true
				}
			}
		}
	}

	trimmed := strings.TrimSpace(text)
	if trimmed == "" && !hasImages {
		return false, true
	}
	if profile != nil && !hasImages {
		for _, exact := range profile.ExactAutoUserTexts {
			if trimmed == strings.TrimSpace(exact) {
				return false, true
			}
		}
		for _, tag := range profile.AutoUserWrapperTags {
			if isWrappedByTag(trimmed, tag) {
				return false, true
			}
		}
	}
	return true, true
}

func inspectUserContent(raw any) (text string, hasImages bool, known bool) {
	switch tv := raw.(type) {
	case nil:
		return "", false, true
	case string:
		return tv, false, true
	case []any:
		var b strings.Builder
		known = true
		for _, item := range tv {
			obj, ok := item.(map[string]any)
			if !ok {
				known = false
				continue
			}
			partType := strings.ToLower(stringField(obj, "type"))
			switch partType {
			case "input_text", "text", "output_text":
				if b.Len() > 0 {
					b.WriteByte('\n')
				}
				b.WriteString(stringField(obj, "text"))
			case "input_image", "image_url", "image":
				hasImages = true
			default:
				known = false
			}
		}
		return b.String(), hasImages, known
	default:
		return "", false, false
	}
}

func finalizeUserEstimate(estimate int, allKnown bool) *int {
	if !allKnown {
		return nil
	}
	v := estimate
	return &v
}
