package conversation

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/bestruirui/octopus/internal/db"
)

const dshStructure175 = "DUUUUUAUACOCOCCCCCOOOOOCCCCCOOOOOCCCCCOOOOOCCCCCOOOOOCOCCCCCCCCOOOOOOOOCCCCCCCCOOOOOOOOCCCCCCCOOOOOOOACCCCCCCOOOOOOOUCCCCCCOOOOOOUCOUUUUCOUCORURURURURURURURURURCORURURURURURCO"
const compressionSeparator = "[The exchange between these two assistant turns was compressed.]"

func buildResponsesFromPattern(t *testing.T, pattern string, includeSeparators bool) []byte {
	t.Helper()
	var items []map[string]any
	var pending []string
	callSeq := 0
	userSeq := 0
	for i := 0; i < len(pattern); i++ {
		ch := pattern[i]
		switch ch {
		case 'D':
			items = append(items, map[string]any{"type": "message", "role": "developer", "content": "dev instructions"})
		case 'U':
			userSeq++
			text := ""
			switch {
			case userSeq <= 2:
				text = fmt.Sprintf("real user prompt %d", userSeq)
			case userSeq <= 6:
				tags := []string{"user_rules", "environment_context", "skills", "additional_metadata"}
				tag := tags[userSeq-3]
				text = fmt.Sprintf("<%s>auto injected %d</%s>", tag, userSeq, tag)
			default:
				if !includeSeparators {
					continue
				}
				text = compressionSeparator
			}
			items = append(items, map[string]any{"type": "message", "role": "user", "content": text})
		case 'A':
			items = append(items, map[string]any{"type": "message", "role": "assistant", "content": "assistant reply"})
		case 'R':
			items = append(items, map[string]any{"type": "reasoning", "summary": []any{}})
		case 'C':
			callSeq++
			id := fmt.Sprintf("call_%d", callSeq)
			pending = append(pending, id)
			items = append(items, map[string]any{"type": "function_call", "call_id": id, "name": "tool_fn", "arguments": "{}"})
		case 'O':
			if len(pending) == 0 {
				t.Fatalf("pattern mismatch at index %d: unmatched O", i)
			}
			id := pending[0]
			pending = pending[1:]
			items = append(items, map[string]any{"type": "function_call_output", "call_id": id, "output": "ok"})
		default:
			t.Fatalf("unknown pattern char %q", ch)
		}
	}
	b, err := json.Marshal(map[string]any{"model": "gpt-6.3-astra", "input": items})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAnalyzeResponsesExact175Sample(t *testing.T) {
	if len(dshStructure175) != 175 {
		t.Fatalf("sample length = %d, want 175", len(dshStructure175))
	}
	raw := buildResponsesFromPattern(t, dshStructure175, true)
	a := Analyze("openai/responses", raw, "outbound", AnalyzeOptions{})
	if !a.Available {
		t.Fatalf("expected available=true, got reason=%q", a.UnavailableReason)
	}
	if a.AlgorithmVersion != "responses-v1" || a.Source != "outbound" {
		t.Fatalf("unexpected meta: algo=%q source=%q", a.AlgorithmVersion, a.Source)
	}
	if a.ItemCount != 175 || a.MessageCount != 31 || a.DeveloperMessages != 1 || a.UserMessages != 27 || a.AssistantMessages != 3 {
		t.Fatalf("message counts mismatch: %+v", a)
	}
	if a.UserInputEstimate == nil || *a.UserInputEstimate != 2 {
		t.Fatalf("userInputEstimate = %v, want 2", a.UserInputEstimate)
	}
	if a.AssistantTurns != 32 || a.AssistantActionTurns != 18 {
		t.Fatalf("turns mismatch: assistantTurns=%d actionTurns=%d, want 32/18", a.AssistantTurns, a.AssistantActionTurns)
	}
	if a.ToolCalls != 64 || a.ToolResults != 64 || a.MatchedToolCalls != 64 || a.ReasoningBlocks != 16 || !a.HasToolCalls {
		t.Fatalf("tool/reasoning mismatch: %+v", a)
	}

	// 移除 21 条压缩分隔消息后的对照组。
	noSep := Analyze("openai/responses", buildResponsesFromPattern(t, dshStructure175, false), "outbound", AnalyzeOptions{})
	if !noSep.Available || noSep.ItemCount != 154 || noSep.UserMessages != 6 {
		t.Fatalf("without separators mismatch: %+v", noSep)
	}
	if noSep.UserInputEstimate == nil || *noSep.UserInputEstimate != 2 {
		t.Fatalf("without separators userInputEstimate = %v, want 2", noSep.UserInputEstimate)
	}
}

func TestAnalyzeResponsesEdgeCases(t *testing.T) {
	// 普通对话。
	plain := `{"model":"gpt","input":[{"type":"message","role":"user","content":"hello"},{"type":"message","role":"assistant","content":"hi"},{"type":"message","role":"user","content":"next"}]}`
	a := Analyze("openai/responses", []byte(plain), "outbound", AnalyzeOptions{})
	if !a.Available || a.UserMessages != 2 || a.AssistantTurns != 1 || a.AssistantActionTurns != 1 || a.HasToolCalls {
		t.Fatalf("plain mismatch: %+v", a)
	}
	if a.UserInputEstimate == nil || *a.UserInputEstimate != 2 {
		t.Fatalf("plain userInputEstimate = %v, want 2", a.UserInputEstimate)
	}

	// 并行 function_call 与多 reasoning 块。
	parallel := `{"model":"gpt","input":[
		{"type":"message","role":"user","content":"run"},
		{"type":"reasoning"},{"type":"reasoning"},
		{"type":"function_call","call_id":"c1"},
		{"type":"function_call","call_id":"c2"},
		{"type":"function_call_output","call_id":"c2"},
		{"type":"function_call_output","call_id":"wrong_id"}
	]}`
	p := Analyze("openai/responses", []byte(parallel), "outbound", AnalyzeOptions{})
	if !p.Available || p.AssistantTurns != 1 || p.AssistantActionTurns != 1 || p.ReasoningBlocks != 2 || p.ToolCalls != 2 || p.ToolResults != 2 || p.MatchedToolCalls != 1 || p.ToolCallGroups != 1 {
		t.Fatalf("parallel mismatch: %+v", p)
	}

	// 未知语义项、截断、增量 previous_response_id、不支持的协议均返回 unavailable。
	if u := Analyze("openai/responses", []byte(`{"input":[{"type":"item_reference","id":"x"}]}`), "outbound", AnalyzeOptions{}); u.Available {
		t.Fatalf("unknown item should be unavailable: %+v", u)
	}
	if tr := Analyze("openai/responses", []byte(plain), "outbound", AnalyzeOptions{Truncated: true}); tr.Available || tr.UnavailableReason != "truncated_body" {
		t.Fatalf("truncated body should be unavailable: %+v", tr)
	}
	if inc := Analyze("openai/responses", []byte(`{"previous_response_id":"resp_1","input":[{"type":"message","role":"user","content":"hi"}]}`), "outbound", AnalyzeOptions{}); inc.Available || inc.UnavailableReason != "incremental_history_incomplete" {
		t.Fatalf("incremental request should be unavailable: %+v", inc)
	}
	if uns := Analyze("openai/embeddings", []byte(`{"input":"hi"}`), "outbound", AnalyzeOptions{}); uns.Available || uns.UnavailableReason != "unsupported_protocol" {
		t.Fatalf("unsupported protocol should be unavailable: %+v", uns)
	}

	// 完整 wrapper 之间夹杂用户文字时不应误判为自动注入消息。
	mixed := "<user_rules>r1</user_rules> real user message <user_rules>r2</user_rules>"
	if isHuman, known := classifyUserMessageText(mixed, false, nil, DefaultClientProfile()); !known || !isHuman {
		t.Fatalf("mixed text should be treated as human input: isHuman=%v known=%v", isHuman, known)
	}
}

func TestAnalyzeChatAndAnthropicProtocols(t *testing.T) {
	chat := `{
		"model":"gpt-4o",
		"messages":[
			{"role":"system","content":"sys"},
			{"role":"user","content":"first"},
			{"role":"assistant","reasoning_content":"think","tool_calls":[{"id":"t1","type":"function"},{"id":"t2","type":"function"}]},
			{"role":"tool","tool_call_id":"t1","content":"ok"},
			{"role":"assistant","reasoning_content":"only reasoning"},
			{"role":"user","content":"second"}
		]
	}`
	ca := Analyze("openai/chat_completions", []byte(chat), "outbound", AnalyzeOptions{})
	if !ca.Available || ca.AlgorithmVersion != "chat-v1" || ca.UserMessages != 2 || ca.ToolCalls != 2 || ca.MatchedToolCalls != 1 || ca.ReasoningBlocks != 2 || ca.AssistantTurns != 2 || ca.AssistantActionTurns != 1 {
		t.Fatalf("chat analysis mismatch: %+v", ca)
	}

	anthropic := `{
		"model":"claude",
		"system":"sys",
		"messages":[
			{"role":"user","content":"hello"},
			{"role":"assistant","content":[{"type":"thinking","thinking":"hmm"},{"type":"tool_use","id":"u1","name":"ls","input":{}}]},
			{"role":"user","content":[{"type":"tool_result","tool_use_id":"u1","content":"ok"}]},
			{"role":"user","content":[{"type":"text","text":"follow up"}]}
		]
	}`
	aa := Analyze("anthropic/messages", []byte(anthropic), "outbound", AnalyzeOptions{})
	// 纯 tool_result 的 user 消息不计入 userMessages / userInputEstimate。
	if !aa.Available || aa.AlgorithmVersion != "anthropic-v1" || aa.UserMessages != 2 || aa.ToolCalls != 1 || aa.ToolResults != 1 || aa.MatchedToolCalls != 1 || aa.ReasoningBlocks != 1 || aa.AssistantTurns != 1 || aa.AssistantActionTurns != 1 {
		t.Fatalf("anthropic analysis mismatch: %+v", aa)
	}
	if aa.UserInputEstimate == nil || *aa.UserInputEstimate != 2 {
		t.Fatalf("anthropic userInputEstimate = %v, want 2", aa.UserInputEstimate)
	}
}

func TestResolveIdentityPriorityAndIsolation(t *testing.T) {
	chain := NewResponseChainStore(100, 0)
	h := http.Header{}
	h.Set("X-Octopus-Session-ID", "sess-explicit")
	id1 := ResolveIdentity(1, h, []byte(`{"conversation_id":"conv-1"}`), "openai/responses", chain)
	if !id1.Available || !id1.Trusted || id1.Source != "header:x-octopus-session-id" {
		t.Fatalf("explicit header mismatch: %+v", id1)
	}
	// 不同 API Key 必须得到不同的隔离会话引用。
	id2 := ResolveIdentity(2, h, nil, "openai/responses", chain)
	if id1.Ref == id2.Ref || id1.RawKey == id2.RawKey {
		t.Fatal("different api keys must not share session identity")
	}

	// previous_response_id 多跳映射还原到同一会话根。
	root := chain.RecordResponse(1, "resp_1", "")
	chain.RecordResponse(1, "resp_2", root)
	idChain := ResolveIdentity(1, nil, []byte(`{"previous_response_id":"resp_2"}`), "openai/responses", chain)
	if !idChain.Available || !idChain.Trusted || idChain.Source != "previous_response_id" {
		t.Fatalf("previous_response_id chain mismatch: %+v", idChain)
	}
	idUnmapped := ResolveIdentity(1, nil, []byte(`{"previous_response_id":"resp_unknown"}`), "openai/responses", chain)
	if idUnmapped.Trusted || idUnmapped.Source != "previous_response_id_unmapped" {
		t.Fatalf("unmapped previous_response_id must be untrusted: %+v", idUnmapped)
	}

	// 降级指纹必须标记为不可信。
	idFP := ResolveIdentity(1, nil, []byte(`{"input":[{"type":"message","role":"user","content":"hi"}]}`), "openai/responses", chain)
	if !idFP.Available || idFP.Trusted || idFP.Source != "fingerprint" {
		t.Fatalf("fingerprint must be untrusted: %+v", idFP)
	}

	// SSE response.completed 事件提取 response.id。
	if rid := ExtractResponseID([]byte(`{"type":"response.completed","response":{"id":"resp_sse_99"}}`), true); rid != "resp_sse_99" {
		t.Fatalf("ExtractResponseID = %q, want resp_sse_99", rid)
	}
}

func TestPersistentResponseChainStoreAndClientProfileAndAnthropicUnknownBlock(t *testing.T) {
	if err := db.InitDB("sqlite", filepath.Join(t.TempDir(), "conv_chain.db"), false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	now := time.Unix(1700000000, 0)
	s1 := NewPersistentResponseChainStore(db.GetDB(), 100, time.Hour)
	s1.nowFunc = func() time.Time { return now }
	root := s1.RecordResponse(7, "resp_a", "")
	s1.RecordResponse(7, "resp_b", root)

	// Simulate restart with a fresh ResponseChainStore backed by the same DB.
	s2 := NewPersistentResponseChainStore(db.GetDB(), 100, time.Hour)
	s2.nowFunc = func() time.Time { return now.Add(10 * time.Minute) }
	resolved, ok := s2.ResolveRoot(7, "resp_b")
	if !ok || resolved != root {
		t.Fatalf("expected persisted root %q after restart, got %q (ok=%v)", root, resolved, ok)
	}
	// Expired entry must not resolve.
	s3 := NewPersistentResponseChainStore(db.GetDB(), 100, time.Hour)
	s3.nowFunc = func() time.Time { return now.Add(2 * time.Hour) }
	if _, ok := s3.ResolveRoot(7, "resp_b"); ok {
		t.Fatal("expired persisted response chain should not resolve")
	}

	// SetDefaultClientProfile / GetDefaultClientProfile concurrency-safe override & reset.
	t.Cleanup(func() { SetDefaultClientProfile(nil) })
	SetDefaultClientProfile(&ClientProfile{
		ExactAutoUserTexts:  []string{"[auto-marker]"},
		AutoUserWrapperTags: []string{"custom_wrapper"},
		TrustedSourceKeys:   []string{"source"},
	})
	gotProfile := GetDefaultClientProfile()
	if len(gotProfile.ExactAutoUserTexts) != 1 || gotProfile.ExactAutoUserTexts[0] != "[auto-marker]" {
		t.Fatalf("unexpected custom default profile: %+v", gotProfile)
	}
	chatRaw := `{"model":"gpt","messages":[{"role":"user","content":"[auto-marker]"},{"role":"user","content":"<custom_wrapper>x</custom_wrapper>"},{"role":"user","content":"human prompt"}]}`
	ca := Analyze("openai/chat_completions", []byte(chatRaw), "outbound", AnalyzeOptions{})
	if !ca.Available || ca.UserInputEstimate == nil || *ca.UserInputEstimate != 1 {
		t.Fatalf("expected custom default profile to classify 1 human input, got %+v", ca)
	}
	SetDefaultClientProfile(nil)
	if len(DefaultClientProfile().AutoUserWrapperTags) == 0 || DefaultClientProfile().AutoUserWrapperTags[0] != "user_rules" {
		t.Fatalf("expected reset to built-in profile, got %+v", DefaultClientProfile())
	}

	// Anthropic unknown assistant block must mark analysis unavailable cleanly.
	anthropicUnknown := `{
		"model":"claude",
		"messages":[
			{"role":"user","content":"hello"},
			{"role":"assistant","content":[{"type":"server_tool_use","id":"x"}]}
		]
	}`
	ua := Analyze("anthropic/messages", []byte(anthropicUnknown), "outbound", AnalyzeOptions{})
	if ua.Available || ua.UnavailableReason != "unknown_assistant_block" {
		t.Fatalf("expected unknown_assistant_block, got %+v", ua)
	}
}
