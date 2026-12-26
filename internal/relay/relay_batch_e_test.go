package relay

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/bestruirui/octopus/internal/extension"
	"github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/op"
	"github.com/bestruirui/octopus/internal/price"
	"github.com/looplj/axonhub/llm"
	"github.com/tidwall/gjson"
)

func TestRelayExtensionPriceQuoteAndFallback(t *testing.T) {
	fixture := newRelayGatewayHarness(t, llm.APIFormatOpenAIChatCompletion, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chatcmpl-price","object":"chat.completion","created":1,"model":"m1","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1000000,"completion_tokens":500000,"total_tokens":1500000}}`)
	}))
	ctx := context.Background()
	custom := model.LLMInfo{Name: fixture.requestModel, LLMPrice: model.LLMPrice{Input: 2, Output: 4}}
	if err := op.LLMCreate(custom, ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := op.LLMDelete(custom.Name, ctx); err != nil {
			t.Error(err)
		}
	})
	mgr, extDir := setupRelayExtManager(t)
	manifest := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: billing-quote
  name: Billing Quote
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
providers:
  - point: model.price_quote
    function: quotePrice
`
	script := `
defineExtension({
  providers: {
    quotePrice(ctx) {
      if (ctx.modelName === "throw/gpt-4o") throw new Error("no quote");
      if (ctx.modelName === "invalid/gpt-4o") return { input: -1 };
      if (!ctx.defaultFound) return { input: 7, output: 8 };
      return { input: ctx.defaultPrice.input + 1, output: ctx.defaultPrice.output + 2 };
    }
  }
});
`
	installTempExtension(t, extDir, mgr, "billing-quote", "1.0.0", manifest, script, nil, true)
	path, body := fixture.nonStreamRequest(t, llm.APIFormatOpenAIChatCompletion)
	checkCost := func(want float64) {
		t.Helper()
		op.RelayLogStoreClear()
		rec, entry := fixture.request(t, llm.APIFormatOpenAIChatCompletion, path, body)
		if rec.Code != http.StatusOK || entry.Cost != want {
			t.Fatalf("status=%d cost=%v, want 200 and %v", rec.Code, entry.Cost, want)
		}
	}
	checkCost(6) // (2 + 1) × 1M + (4 + 2) × 0.5M
	preset := price.Preset("gpt-4o")
	if preset == nil {
		t.Fatal("missing gpt-4o fixture preset")
	}
	if got := price.GetLLMPrice(" GPT-4O "); got == nil || got.Input != preset.Input+1 || got.Output != preset.Output+2 {
		t.Fatalf("provider did not receive preset price: %+v", got)
	}
	for _, name := range []string{"throw/gpt-4o", "invalid/gpt-4o"} {
		if got := price.GetLLMPrice(name); got == nil || *got != *preset {
			t.Fatalf("%s did not fall back to preset: %+v", name, got)
		}
	}
	if _, err := mgr.SetEnabled(ctx, "billing-quote", false); err != nil {
		t.Fatal(err)
	}
	checkCost(4)
}

func TestRelayExtensionResponseRewritePreservesUsage(t *testing.T) {
	fixture := newRelayGatewayHarness(t, llm.APIFormatOpenAIChatCompletion, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chatcmpl-resp-1","object":"chat.completion","created":1,"model":"m1","choices":[{"index":0,"message":{"role":"assistant","content":"orig-answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":11,"completion_tokens":7,"total_tokens":18}}`)
	}))

	mgr, extDir := setupRelayExtManager(t)
	manifest := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: resp-rewriter
  name: Resp Rewriter
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
permissions:
  - response.read
  - response.write
hooks:
  - onOutboundResponse
`
	script := `
defineExtension({
  hooks: {
    onOutboundResponse(ctx) {
      return ctx.rewriteResponse([
        { op: "replace", path: "/choices/0/message/content", value: "modified-answer" }
      ], "rewrite_body");
    }
  }
});
`
	installTempExtension(t, extDir, mgr, "resp-rewriter", "1.0.0", manifest, script, []extension.Permission{
		extension.PermResponseRead,
		extension.PermResponseWrite,
	}, true)
	if _, err := mgr.CreateBinding(context.Background(), &model.ExtensionBinding{
		ExtensionID: "resp-rewriter",
		ScopeType:   "channel",
		ScopeID:     strconvItoa(fixture.channel.ID),
		Enabled:     true,
		Mode:        "enforce",
	}); err != nil {
		t.Fatal(err)
	}

	path, body := fixture.nonStreamRequest(t, llm.APIFormatOpenAIChatCompletion)
	recorder, relayLog := fixture.request(t, llm.APIFormatOpenAIChatCompletion, path, body)
	if recorder.Code != http.StatusOK || relayLog.State != op.RelayLogStateSuccess {
		t.Fatalf("expected success, got code=%d state=%s err=%s body=%s", recorder.Code, relayLog.State, relayLog.Error, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "modified-answer") {
		t.Fatalf("expected rewritten content in client body: %s", recorder.Body.String())
	}
	if relayLog.InputTokens != 11 || relayLog.OutputTokens != 7 {
		t.Fatalf("expected original usage preserved (11/7), got input=%d output=%d", relayLog.InputTokens, relayLog.OutputTokens)
	}
}

func TestRelayExtensionStreamEventRewritePreservesDoneAndUsage(t *testing.T) {
	fixture := newRelayGatewayHarness(t, llm.APIFormatOpenAIChatCompletion, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read upstream request: %v", err)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"id\":\"chatcmpl-s1\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"m1\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"raw-chunk\"},\"finish_reason\":null}]}\n\n")
		if gjson.GetBytes(body, "stream_options.include_usage").Type == gjson.True {
			_, _ = io.WriteString(w, "data: {\"id\":\"chatcmpl-s1\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"m1\",\"choices\":[],\"usage\":{\"prompt_tokens\":13,\"completion_tokens\":5,\"total_tokens\":18}}\n\n")
		}
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))

	mgr, extDir := setupRelayExtManager(t)
	manifest := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: stream-rewriter
  name: Stream Rewriter
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
permissions:
  - request.read.outbound
  - route.filter
  - stream.read
  - stream.write
hooks:
  - beforeDispatch
  - onStreamEvent
`
	script := `
defineExtension({
  hooks: {
    beforeDispatch(ctx) {
      const options = ctx.outbound.body.stream_options;
      return options && options.include_usage === true ? ctx.pass() : ctx.skip("missing_usage");
    },
    onStreamEvent(ctx) {
      if (ctx.streamEvent && ctx.streamEvent.data && ctx.streamEvent.data.choices && ctx.streamEvent.data.choices.length > 0) {
        return ctx.rewriteEvent([
          { op: "replace", path: "/choices/0/delta/content", value: "safe-chunk" }
        ], "rewrite_delta");
      }
      return ctx.pass();
    }
  }
});
`
	installTempExtension(t, extDir, mgr, "stream-rewriter", "1.0.0", manifest, script, []extension.Permission{
		extension.PermRequestReadOutbound,
		extension.PermRouteFilter,
		extension.PermStreamRead,
		extension.PermStreamWrite,
	}, true)
	if _, err := mgr.CreateBinding(context.Background(), &model.ExtensionBinding{
		ExtensionID: "stream-rewriter",
		ScopeType:   "channel",
		ScopeID:     strconvItoa(fixture.channel.ID),
		Enabled:     true,
		Mode:        "enforce",
	}); err != nil {
		t.Fatal(err)
	}

	path, body := fixture.nonStreamRequest(t, llm.APIFormatOpenAIChatCompletion)
	body = strings.Replace(body, "{", `{"stream":true,`, 1)
	recorder, relayLog := fixture.request(t, llm.APIFormatOpenAIChatCompletion, path, body)
	if recorder.Code != http.StatusOK || relayLog.State != op.RelayLogStateSuccess {
		t.Fatalf("expected stream success, got code=%d state=%s err=%s body=%s", recorder.Code, relayLog.State, relayLog.Error, recorder.Body.String())
	}
	respBody := recorder.Body.String()
	if !strings.Contains(respBody, "safe-chunk") {
		t.Fatalf("expected rewritten chunk in SSE stream: %s", respBody)
	}
	if !strings.Contains(respBody, "[DONE]") {
		t.Fatalf("expected [DONE] preserved in SSE stream: %s", respBody)
	}
	if relayLog.InputTokens != 13 || relayLog.OutputTokens != 5 {
		t.Fatalf("expected original stream usage preserved (13/5), got input=%d output=%d", relayLog.InputTokens, relayLog.OutputTokens)
	}
}

func TestRelayExtensionOnErrorStopsFallback(t *testing.T) {
	var fallbackHits atomic.Int32
	fixture := newRelayGatewayHarness(t, llm.APIFormatOpenAIChatCompletion, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, `{"error":{"message":"boom","type":"server_error"}}`)
	}))
	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fallbackHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"fb","object":"chat.completion","created":1,"model":"fb","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(fallback.Close)
	fixture.addFallback(t, fallback.URL)

	mgr, extDir := setupRelayExtManager(t)
	manifest := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: err-mapper
  name: Error Mapper
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
permissions:
  - route.reject
hooks:
  - onError
`
	script := `
defineExtension({
  hooks: {
    onError(ctx) {
      if (ctx.error && ctx.error.statusCode === 502) {
        return ctx.reject("mapped_bad_gateway", "custom mapped failure", 422);
      }
      return ctx.pass();
    }
  }
});
`
	installTempExtension(t, extDir, mgr, "err-mapper", "1.0.0", manifest, script, []extension.Permission{
		extension.PermRouteReject,
	}, true)
	if _, err := mgr.CreateBinding(context.Background(), &model.ExtensionBinding{
		ExtensionID: "err-mapper",
		ScopeType:   "channel",
		ScopeID:     strconvItoa(fixture.channel.ID),
		Enabled:     true,
		Mode:        "enforce",
	}); err != nil {
		t.Fatal(err)
	}

	path, body := fixture.nonStreamRequest(t, llm.APIFormatOpenAIChatCompletion)
	recorder, _ := fixture.request(t, llm.APIFormatOpenAIChatCompletion, path, body)
	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected mapped 422 error, got %d body=%s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "custom mapped failure") {
		t.Fatalf("expected mapped message in body: %s", recorder.Body.String())
	}
	if fallbackHits.Load() != 0 {
		t.Fatalf("expected onError reject to stop fallback, got %d fallback hits", fallbackHits.Load())
	}
}
