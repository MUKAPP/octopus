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
	"github.com/looplj/axonhub/llm"
)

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
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"id\":\"chatcmpl-s1\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"m1\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"raw-chunk\"},\"finish_reason\":null}]}\n\n")
		_, _ = io.WriteString(w, "data: {\"id\":\"chatcmpl-s1\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"m1\",\"choices\":[],\"usage\":{\"prompt_tokens\":13,\"completion_tokens\":5,\"total_tokens\":18}}\n\n")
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
  - stream.read
  - stream.write
hooks:
  - onStreamEvent
`
	script := `
defineExtension({
  hooks: {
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
