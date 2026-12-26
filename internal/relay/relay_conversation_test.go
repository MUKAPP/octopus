package relay

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bestruirui/octopus/internal/extension"
	"github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/op"
	"github.com/gin-gonic/gin"
	"github.com/looplj/axonhub/llm"
)

const openAIReasoningSigFixture = "gAAAAABpg2hk4yLqQUPBKlNLPwYE5lSfBmhv0P1P10QyeNeFLD2yVYYnLJY8"

func buildSynthResponsesBody(modelName string, userCount, actionTurns, reasoningOnlyTurns int, withToolPair bool, reasoningSig ...string) string {
	sig := openAIReasoningSigFixture
	if len(reasoningSig) > 0 && reasoningSig[0] != "" {
		sig = reasoningSig[0]
	}
	var items []map[string]any
	for i := range userCount {
		items = append(items, map[string]any{"type": "message", "role": "user", "content": fmt.Sprintf("user-%d", i+1)})
	}
	if withToolPair && actionTurns > 0 {
		items = append(items, map[string]any{"type": "function_call", "call_id": "pair_1", "name": "fn", "arguments": "{}"})
		items = append(items, map[string]any{"type": "function_call_output", "call_id": "pair_1", "output": "ok"})
		actionTurns--
	}
	for range actionTurns {
		items = append(items, map[string]any{"type": "message", "role": "assistant", "content": "act"})
		items = append(items, map[string]any{"type": "message", "role": "developer", "content": "sep"})
	}
	for i := range reasoningOnlyTurns {
		// 使用合法 OpenAI gAAAA 前缀签名时 axonhub 会把 reasoning 保留到最终出站；
		// 传入非 OpenAI 签名时出站会裁掉 reasoning，用于验证 beforeDispatch 始终基于最终出站正文判断。
		items = append(items, map[string]any{"type": "reasoning", "id": fmt.Sprintf("rs_%d", i), "summary": []any{map[string]any{"type": "summary_text", "text": "thinking"}}, "encrypted_content": sig})
		items = append(items, map[string]any{"type": "message", "role": "developer", "content": "sep"})
	}
	b, _ := json.Marshal(map[string]any{"model": modelName, "input": items})
	return string(b)
}

func TestRelayConversationGuardMatrixAndResponseChain(t *testing.T) {
	var primaryHits, fallbackHits atomic.Int32
	var respSeq atomic.Int32

	fixture := newRelayGatewayHarness(t, llm.APIFormatOpenAIResponse, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		primaryHits.Add(1)
		n := respSeq.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"id":"resp_chain_%d","object":"response","status":"completed","model":"m","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok-primary"}]}],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`, n)
	}))
	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fallbackHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"resp_fb","object":"response","status":"completed","model":"m","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok-fallback"}]}],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`)
	}))
	t.Cleanup(fallback.Close)
	fixture.addFallback(t, fallback.URL)

	mgr, extDir := setupRelayExtManager(t)
	manifest := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: test-window-guard
  name: Test Window Guard
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
permissions:
  - conversation.read.outbound
  - route.filter
  - config.read
  - session.read
hooks:
  - onSessionResolved
  - beforeDispatch
config:
  minTurns: 15
  maxTurns: 100
  minUserMessages: 2
  requireToolCalls: true
`
	script := `
defineExtension({
  hooks: {
    onSessionResolved(ctx) {
      return ctx.pass({ trusted: Boolean(ctx.session && ctx.session.trusted) })
    },
    beforeDispatch(ctx) {
      const s = ctx.outbound && ctx.outbound.conversation
      if (!s || !s.available) return ctx.skip('context_unavailable')
      if (s.assistantActionTurns < ctx.config.minTurns) return ctx.skip('action_turns_below_min', { action: s.assistantActionTurns, visible: s.assistantTurns })
      if (s.assistantTurns >= ctx.config.maxTurns) return ctx.skip('assistant_turns_exhausted', { action: s.assistantActionTurns, visible: s.assistantTurns })
      if (s.userInputEstimate == null || s.userInputEstimate < ctx.config.minUserMessages) return ctx.skip('user_inputs_insufficient')
      if (ctx.config.requireToolCalls && s.matchedToolCalls === 0) return ctx.skip('tool_pair_missing')
      return ctx.pass({ action: s.assistantActionTurns, visible: s.assistantTurns })
    }
  }
})
`
	installTempExtension(t, extDir, mgr, "test-window-guard", "1.0.0", manifest, script, []extension.Permission{
		extension.PermConversationReadOutbound,
		extension.PermRouteFilter,
		extension.PermConfigRead,
		extension.PermSessionRead,
	}, true)

	if _, err := mgr.CreateBinding(context.Background(), &model.ExtensionBinding{
		ExtensionID: "test-window-guard",
		ScopeType:   "channel",
		ScopeID:     strconvItoa(fixture.channel.ID),
		Enabled:     true,
		Required:    true,
		Mode:        "enforce",
		QuotaJSON:   `{"scope":"upstreamAccount","accountRef":"matrix-pool","maxCalls":100,"onUnknown":"skip_candidate"}`,
	}); err != nil {
		t.Fatal(err)
	}

	send := func(body, sid string) *httptest.ResponseRecorder {
		router := gin.New()
		router.POST("/v1/responses", func(c *gin.Context) {
			c.Set("api_key_id", fixture.apiKey.ID)
			c.Next()
		}, Handler(llm.APIFormatOpenAIResponse))
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		if sid != "" {
			req.Header.Set("X-Octopus-Session-ID", sid)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	// 1) (14 action, 32 visible, 0 calls) -> 跳过（纯推理不能补足最低动作段）
	send(buildSynthResponsesBody(fixture.requestModel, 2, 14, 18, true), "sess-14")
	if primaryHits.Load() != 0 || fallbackHits.Load() != 1 {
		t.Fatalf("14/32 should skip primary: primary=%d fallback=%d", primaryHits.Load(), fallbackHits.Load())
	}

	// 2) (15 action, 15 visible, 0 calls) -> 放行
	send(buildSynthResponsesBody(fixture.requestModel, 2, 15, 0, true), "sess-15")
	if primaryHits.Load() != 1 || fallbackHits.Load() != 1 {
		t.Fatalf("15/15 should hit primary: primary=%d fallback=%d", primaryHits.Load(), fallbackHits.Load())
	}

	// 3) 无工具调用配对 -> 跳过
	send(buildSynthResponsesBody(fixture.requestModel, 2, 16, 0, false), "sess-notool")
	if primaryHits.Load() != 1 || fallbackHits.Load() != 2 {
		t.Fatalf("missing tool pair should skip primary: primary=%d fallback=%d", primaryHits.Load(), fallbackHits.Load())
	}

	// 4) (80 action, 100 visible, 3 calls) -> 跳过（先触发可见助手段上限）
	send(buildSynthResponsesBody(fixture.requestModel, 2, 80, 20, true), "sess-100")
	if primaryHits.Load() != 1 || fallbackHits.Load() != 3 {
		t.Fatalf("80/100 should skip primary: primary=%d fallback=%d", primaryHits.Load(), fallbackHits.Load())
	}

	// 5) 缺少可信会话 ID -> 按 quota.onUnknown 跳过受保护渠道
	send(buildSynthResponsesBody(fixture.requestModel, 2, 18, 0, true), "")
	if primaryHits.Load() != 1 || fallbackHits.Load() != 4 {
		t.Fatalf("untrusted/missing session id should skip primary: primary=%d fallback=%d", primaryHits.Load(), fallbackHits.Load())
	}

	// 6) 通过 previous_response_id 继承会话根（第一次请求已记录 resp_chain_1 -> sess-15）。
	root, ok := mgr.ResponseChain().ResolveRoot(fixture.apiKey.ID, "resp_chain_1")
	if !ok || root != "octopus:sess-15" {
		t.Fatalf("expected response chain root octopus:sess-15, got ok=%v root=%q", ok, root)
	}
	chainBody := buildSynthResponsesBody(fixture.requestModel, 2, 18, 0, true)
	var m map[string]any
	_ = json.Unmarshal([]byte(chainBody), &m)
	m["previous_response_id"] = "resp_chain_1"
	chained, _ := json.Marshal(m)
	send(string(chained), "")
	if primaryHits.Load() != 2 || fallbackHits.Load() != 4 {
		t.Fatalf("chained previous_response_id should hit primary using inherited session: primary=%d fallback=%d", primaryHits.Load(), fallbackHits.Load())
	}

	// 7) 入站含 100 段（80 动作 + 20 非 OpenAI 签名推理），axonhub 出站裁掉推理后仅剩 80 段：
	// beforeDispatch 必须以最终出站 body（80 段）为准，放行主渠道。
	send(buildSynthResponsesBody(fixture.requestModel, 2, 80, 20, true, "non_openai_sig"), "sess-outbound-wins")
	if primaryHits.Load() != 3 || fallbackHits.Load() != 4 {
		t.Fatalf("outbound-trimmed 80 turns should hit primary: primary=%d fallback=%d", primaryHits.Load(), fallbackHits.Load())
	}

	// 确认日志记录存在且不污染主流程。
	if len(op.RelayLogStoreList(nil, nil, 1, 20)) == 0 {
		t.Fatal("expected relay logs to be recorded")
	}
}
