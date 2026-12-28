package relay

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bestruirui/octopus/internal/db"
	"github.com/bestruirui/octopus/internal/extension"
	"github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/op"
	"github.com/bestruirui/octopus/internal/relay/balancer"
	"github.com/gin-gonic/gin"
	"github.com/looplj/axonhub/llm"
	"github.com/tidwall/gjson"
)

func TestM3ZeroOverheadFastPath(t *testing.T) {
	fixture := newRelayGatewayHarness(t, llm.APIFormatOpenAIResponse, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if gjson.GetBytes(body, "stream").Bool() {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_fast_stream_1\",\"status\":\"completed\",\"model\":\"m\",\"output\":[{\"type\":\"message\",\"role\":\"assistant\",\"content\":[{\"type\":\"output_text\",\"text\":\"ok\"}]}],\"usage\":{\"input_tokens\":1,\"output_tokens\":1,\"total_tokens\":2}}}\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"resp_fast_nonstream_1","object":"response","status":"completed","model":"m","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`)
	}))

	mgr, extDir := setupRelayExtManager(t)
	// Installed but disabled extension: must keep hasExtensionWork() == false.
	installTempExtension(t, extDir, mgr, "disabled-ext", "1.0.0", `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: disabled-ext
  name: Disabled Ext
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
permissions:
  - session.read
hooks:
  - onSessionResolved
`, `defineExtension({ hooks: { onSessionResolved(ctx) { return ctx.pass(); } } });`, []extension.Permission{extension.PermSessionRead}, false)

	// Non-streaming fast path must not record response IDs into ResponseChain.
	reqBody := fmt.Sprintf(`{"model":%q,"input":"hello"}`, fixture.requestModel)
	rec1, _ := fixture.request(t, llm.APIFormatOpenAIResponse, "/v1/responses", reqBody)
	if rec1.Code != http.StatusOK {
		t.Fatalf("non-stream failed: code=%d body=%s", rec1.Code, rec1.Body.String())
	}
	if root, ok := mgr.ResponseChain().ResolveRoot(fixture.apiKey.ID, "resp_fast_nonstream_1"); ok {
		t.Fatalf("zero-overhead fast path unexpectedly recorded non-stream response ID: root=%q", root)
	}

	// Streaming fast path must not record response IDs into ResponseChain.
	op.RelayLogStoreClear()
	streamBody := fmt.Sprintf(`{"model":%q,"input":"hello","stream":true}`, fixture.requestModel)
	rec2, _ := fixture.request(t, llm.APIFormatOpenAIResponse, "/v1/responses", streamBody)
	if rec2.Code != http.StatusOK {
		t.Fatalf("stream failed: code=%d body=%s", rec2.Code, rec2.Body.String())
	}
	if root, ok := mgr.ResponseChain().ResolveRoot(fixture.apiKey.ID, "resp_fast_stream_1"); ok {
		t.Fatalf("zero-overhead fast path unexpectedly recorded stream response ID: root=%q", root)
	}

	// Direct guard checks on recordResponseID & commitResponseChain with nil/inactive extension state.
	var nilAttempt *relayAttempt
	nilAttempt.recordResponseID([]byte(`{"id":"resp_should_ignore"}`), false)
	nilAttempt.commitResponseChain()

	inactiveAttempt := &relayAttempt{
		relayRun: &relayRun{
			extManager:  mgr,
			extSnapshot: mgr.Snapshot(),
		},
	}
	inactiveAttempt.recordResponseID([]byte(`{"id":"resp_should_ignore_2"}`), false)
	if inactiveAttempt.capturedResponseID != "" {
		t.Fatalf("expected empty capturedResponseID when !hasExtensionWork(), got %q", inactiveAttempt.capturedResponseID)
	}
	inactiveAttempt.commitResponseChain()
	if _, ok := mgr.ResponseChain().ResolveRoot(0, "resp_should_ignore_2"); ok {
		t.Fatal("commitResponseChain should be no-op when !hasExtensionWork()")
	}
}

func TestM3PermRouteRejectInQuotaFailure(t *testing.T) {
	var primaryHits, fallbackHits atomic.Int32
	fixture := newRelayGatewayHarness(t, llm.APIFormatOpenAIChatCompletion, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		primaryHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chatcmpl-p","object":"chat.completion","created":1,"model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"primary"},"finish_reason":"stop"}]}`)
	}))
	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fallbackHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chatcmpl-fb","object":"chat.completion","created":1,"model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"fallback"},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(fallback.Close)
	fixture.addFallback(t, fallback.URL)

	mgr, extDir := setupRelayExtManager(t)
	manifest := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: quota-perm-ext
  name: Quota Perm Ext
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
permissions:
  - route.filter
  - route.reject
hooks:
  - beforeDispatch
`
	script := `defineExtension({ hooks: { beforeDispatch() { return { action: "pass" }; } } });`
	// Grant only route.filter (NOT route.reject).
	installedExt := installTempExtension(t, extDir, mgr, "quota-perm-ext", "1.0.0", manifest, script, []extension.Permission{
		extension.PermRouteFilter,
	}, true)
	binding, err := mgr.CreateBinding(context.Background(), &model.ExtensionBinding{
		ExtensionID: "quota-perm-ext",
		ScopeType:   "channel",
		ScopeID:     strconvItoa(fixture.channel.ID),
		Enabled:     true,
		Mode:        "enforce",
		OnMismatch:  "reject_request",
		QuotaJSON:   `{"scope":"upstreamAccount","accountRef":"perm-pool","maxCalls":1,"onUnknown":"reject_request"}`,
	})
	if err != nil {
		t.Fatal(err)
	}

	path, body := fixture.nonStreamRequest(t, llm.APIFormatOpenAIChatCompletion)
	sendWithSession := func(sid string) *httptest.ResponseRecorder {
		router := gin.New()
		router.POST(path, func(c *gin.Context) {
			c.Set("api_key_id", fixture.apiKey.ID)
			c.Next()
		}, Handler(llm.APIFormatOpenAIChatCompletion))
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		if sid != "" {
			req.Header.Set("X-Octopus-Session-ID", sid)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	// Missing session ID without PermRouteReject: must NOT reject (must skip candidate and fall back).
	recNoSid := sendWithSession("")
	if recNoSid.Code != http.StatusOK || fallbackHits.Load() != 1 || primaryHits.Load() != 0 {
		t.Fatalf("without PermRouteReject, onUnknown=reject_request must degrade to skip_candidate: code=%d primary=%d fallback=%d body=%s",
			recNoSid.Code, primaryHits.Load(), fallbackHits.Load(), recNoSid.Body.String())
	}

	// Call 1 with session ID consumes primary quota.
	rec1 := sendWithSession("sess-perm-1")
	if rec1.Code != http.StatusOK || primaryHits.Load() != 1 {
		t.Fatalf("first call expected primary hit: code=%d primary=%d", rec1.Code, primaryHits.Load())
	}

	// Call 2 hits maxCalls=1 without PermRouteReject: must NOT reject 429, must skip and hit fallback.
	rec2 := sendWithSession("sess-perm-1")
	if rec2.Code != http.StatusOK || fallbackHits.Load() != 2 || primaryHits.Load() != 1 {
		t.Fatalf("without PermRouteReject, limit reached must degrade to skip_candidate: code=%d primary=%d fallback=%d body=%s",
			rec2.Code, primaryHits.Load(), fallbackHits.Load(), rec2.Body.String())
	}

	// Now grant PermRouteReject on the installed extension -> call 3 MUST reject 429 without fallback.
	if _, err := mgr.UpdatePermissions(context.Background(), "quota-perm-ext", []extension.Permission{
		extension.PermRouteFilter,
		extension.PermRouteReject,
	}, installedExt.Revision); err != nil {
		t.Fatal(err)
	}
	_ = binding
	rec3 := sendWithSession("sess-perm-1")
	if rec3.Code != http.StatusTooManyRequests || fallbackHits.Load() != 2 {
		t.Fatalf("with PermRouteReject, limit reached must reject 429 without fallback: code=%d fallback=%d body=%s",
			rec3.Code, fallbackHits.Load(), rec3.Body.String())
	}
}

func TestM3SendingGateQuotaFailureIsolationAndProbeRelease(t *testing.T) {
	var primaryHits, fallbackHits atomic.Int32
	fixture := newRelayGatewayHarness(t, llm.APIFormatOpenAIChatCompletion, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		primaryHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fallbackHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chatcmpl-fb","object":"chat.completion","created":1,"model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"ok-fb"},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(fallback.Close)
	fixture.addFallback(t, fallback.URL)

	primaryKey := fixture.channel.Keys[0]
	t.Cleanup(func() {
		_ = balancer.ResetCircuit(context.Background(), fixture.channel.ID, primaryKey.ID, fixture.requestModel)
	})

	// Set up circuit breaker on primary channel as Open with expired cooldown (so Pass 0 AcquireProbe takes HalfOpen probe).
	if err := op.SettingSetString(model.SettingKeyCircuitBreakerEnabled, "true"); err != nil {
		t.Fatal(err)
	}
	if err := op.SettingSetString(model.SettingKeyCircuitBreakerCooldown, "1"); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		balancer.RecordFailure(fixture.channel.ID, primaryKey.ID, fixture.requestModel)
	}
	if state, _ := balancer.GetCircuitState(fixture.channel.ID, primaryKey.ID, fixture.requestModel); state != balancer.StateOpen {
		t.Fatalf("expected StateOpen, got %v", state)
	}
	time.Sleep(1100 * time.Millisecond)

	mgr, _ := setupRelayExtManager(t)
	if _, err := mgr.CreateBinding(context.Background(), &model.ExtensionBinding{
		ExtensionID: "quota-only",
		ScopeType:   "channel",
		ScopeID:     strconvItoa(fixture.channel.ID),
		Enabled:     true,
		Mode:        "enforce",
		QuotaJSON:   `{"scope":"upstreamAccount","accountRef":"gate-fail-pool","maxCalls":5,"onUnknown":"skip_candidate"}`,
	}); err != nil {
		t.Fatal(err)
	}

	// Cause ChargeQuota to fail inside RoundTrip right before HTTP dispatch.
	if err := db.GetDB().Exec(`CREATE TRIGGER fail_gate_charge BEFORE UPDATE OF charged_calls ON extension_session_state
		WHEN NEW.quota_scope_id = 'upstreamAccount:gate-fail-pool' BEGIN SELECT RAISE(ABORT, 'simulated charge failure'); END`).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.GetDB().Exec(`DROP TRIGGER IF EXISTS fail_gate_charge`).Error
	})

	beforeStats := op.StatsChannelGet(fixture.channel.ID)
	path, body := fixture.nonStreamRequest(t, llm.APIFormatOpenAIChatCompletion)
	router := gin.New()
	router.POST(path, func(c *gin.Context) {
		c.Set("api_key_id", fixture.apiKey.ID)
		c.Next()
	}, Handler(llm.APIFormatOpenAIChatCompletion))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Octopus-Session-ID", "sess-gate-fail")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK || primaryHits.Load() != 0 || fallbackHits.Load() != 1 {
		t.Fatalf("expected primary skipped before HTTP and fallback success: code=%d primary=%d fallback=%d body=%s",
			rec.Code, primaryHits.Load(), fallbackHits.Load(), rec.Body.String())
	}

	// Channel failure stats must NOT be polluted.
	afterStats := op.StatsChannelGet(fixture.channel.ID)
	if afterStats.RequestFailed != beforeStats.RequestFailed {
		t.Fatalf("sending gate failure polluted channel RequestFailed: before=%+v after=%+v", beforeStats, afterStats)
	}

	// Circuit state must be restored from HalfOpen -> Open (NOT stuck in HalfOpen).
	if state, _ := balancer.GetCircuitState(fixture.channel.ID, primaryKey.ID, fixture.requestModel); state != balancer.StateOpen {
		t.Fatalf("expected HalfOpen probe released back to StateOpen, got %v", state)
	}

	// Attempt log must show AttemptSkipped with reason quota_charge_failed (NOT AttemptFailed).
	relayLog := fixture.finalLog(t)
	if len(relayLog.Attempts) < 2 {
		t.Fatalf("expected at least 2 attempts, got %#v", relayLog.Attempts)
	}
	if relayLog.Attempts[0].Status != model.AttemptSkipped || relayLog.Attempts[0].Msg != "quota_charge_failed" {
		t.Fatalf("expected AttemptSkipped/quota_charge_failed, got %#v", relayLog.Attempts[0])
	}

	// Quota ledger must have 0 reserved and 0 charged.
	states, err := mgr.State().ListQuotaStates(context.Background(), "quota-only", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range states {
		if st.ReservedCalls != 0 || st.ChargedCalls != 0 {
			t.Fatalf("unsent attempt leaked quota count: %+v", st)
		}
	}
}

func TestM3HandlerKeyAcquireBeforeHooksOriginalModelAndOutboundOrder(t *testing.T) {
	var upstreamBody atomic.Value
	var upstreamHeaders atomic.Value
	fixture := newRelayGatewayHarness(t, llm.APIFormatOpenAIChatCompletion, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		upstreamBody.Store(string(b))
		upstreamHeaders.Store(r.Header.Clone())
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chatcmpl-ord","object":"chat.completion","created":1,"model":"deepseek-chat","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}))

	// Configure channel with ParamOverride + CustomHeader + DeepSeek model.
	overrideJSON := `{"temperature":0.7}`
	customHeaders := []model.CustomHeader{{HeaderKey: "X-Chan-Opt", HeaderValue: "from-channel"}}
	if _, err := op.ChannelUpdate(&model.ChannelUpdateRequest{
		ID:            fixture.channel.ID,
		ParamOverride: &overrideJSON,
		CustomHeader:  &customHeaders,
	}, context.Background()); err != nil {
		t.Fatal(err)
	}
	// Add a group item for "deepseek-chat" and restrict APIKey SupportedModels.
	aliasModel := "alias-orig-model"
	targetModel := "deepseek-chat"
	if _, err := op.GroupUpdate(&model.GroupUpdateRequest{
		ID: fixture.group.ID,
		ItemsToAdd: []model.GroupItemAddRequest{
			{ChannelID: fixture.channel.ID, ModelName: targetModel, Priority: 0, Weight: 1},
		},
	}, context.Background()); err != nil {
		t.Fatal(err)
	}
	// Rename group to targetModel so GroupGetEnabledMap finds it after onRequestReceived rewrites model.
	if _, err := op.GroupUpdate(&model.GroupUpdateRequest{
		ID:   fixture.group.ID,
		Name: &targetModel,
	}, context.Background()); err != nil {
		t.Fatal(err)
	}

	keyRec := fixture.apiKey
	keyRec.SupportedModels = targetModel
	if err := op.APIKeyUpdate(&keyRec, context.Background()); err != nil {
		t.Fatal(err)
	}

	mgr, extDir := setupRelayExtManager(t)
	var mu sync.Mutex
	seenOriginalModels := make(map[string]string)
	var stepASawTemp bool
	var stepASawHeader bool
	var stepDSawReasoning bool
	var stepDSawActionTurns int
	var patchVersions []float64

	manifest := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: order-guard
  name: Order Guard
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
permissions:
  - request.read.raw
  - request.write.raw
  - request.read.normalized
  - request.read.headers
  - request.read.outbound
  - request.write.outbound
  - conversation.read.outbound
  - session.read
  - route.filter
hooks:
  - onRequestReceived
  - onRequestParsed
  - onSessionResolved
  - beforeRoute
  - onOutboundRequest
  - beforeDispatch
`
	script := `
defineExtension({
  hooks: {
    onRequestReceived(ctx) {
      return ctx.rewriteRequest([{ op: "replace", path: "/model", value: "deepseek-chat" }], "alias_rewrite", {
        originalModel: ctx.originalModel,
        pv: ctx.patchContext ? ctx.patchContext.patchVersion : -1
      });
    },
    onRequestParsed(ctx) {
      return ctx.pass({ originalModel: ctx.originalModel, pv: ctx.patchContext ? ctx.patchContext.patchVersion : -1 });
    },
    onSessionResolved(ctx) {
      return ctx.pass({ originalModel: ctx.originalModel });
    },
    beforeRoute(ctx) {
      return ctx.pass({ originalModel: ctx.originalModel });
    },
    onOutboundRequest(ctx) {
      const body = ctx.outbound && ctx.outbound.body ? ctx.outbound.body : {};
      const hdrs = ctx.outbound && ctx.outbound.headers ? ctx.outbound.headers : {};
      const sawTemp = body.temperature === 0.7;
      const sawHdr = hdrs["x-chan-opt"] === "from-channel";
      // Add an assistant message with tool_calls but WITHOUT reasoning_content so Step C must patch it after Step B!
      const msgs = [
        { role: "user", content: "hi" },
        { role: "assistant", content: "", tool_calls: [{ id: "tc_1", type: "function", function: { name: "f", arguments: "{}" } }] },
        { role: "tool", tool_call_id: "tc_1", content: "ok" }
      ];
      return ctx.rewriteRequest([{ op: "replace", path: "/messages", value: msgs }], "outbound_msgs", {
        sawTemp: sawTemp,
        sawHdr: sawHdr,
        pv: ctx.patchContext ? ctx.patchContext.patchVersion : -1
      });
    },
    beforeDispatch(ctx) {
      const body = ctx.outbound && ctx.outbound.body ? ctx.outbound.body : {};
      const conv = ctx.outbound && ctx.outbound.conversation ? ctx.outbound.conversation : {};
      const assistantMsg = body.messages && body.messages[1] ? body.messages[1] : {};
      const hasReasoning = Object.prototype.hasOwnProperty.call(assistantMsg, "reasoning_content");
      return ctx.pass({
        originalModel: ctx.originalModel,
        hasReasoning: hasReasoning,
        actionTurns: conv.assistantActionTurns || 0,
        pv: ctx.patchContext ? ctx.patchContext.patchVersion : -1
      });
    }
  }
});
`
	installTempExtension(t, extDir, mgr, "order-guard", "1.0.0", manifest, script, []extension.Permission{
		extension.PermRequestReadRaw,
		extension.PermRequestWriteRaw,
		extension.PermRequestReadNormalized,
		extension.PermRequestReadHeaders,
		extension.PermRequestReadOutbound,
		extension.PermRequestWriteOutbound,
		extension.PermConversationReadOutbound,
		extension.PermSessionRead,
		extension.PermRouteFilter,
	}, true)
	if _, err := mgr.CreateBinding(context.Background(), &model.ExtensionBinding{
		ExtensionID: "order-guard",
		ScopeType:   "global",
		Enabled:     true,
		Mode:        "enforce",
	}); err != nil {
		t.Fatal(err)
	}

	// Capture Step A/B/C/D audit records directly from ExtensionAudit.
	reqBody := fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":"hello"}]}`, aliasModel)
	router := gin.New()
	router.POST("/v1/chat/completions", func(c *gin.Context) {
		c.Set("api_key_id", fixture.apiKey.ID)
		c.Next()
	}, Handler(llm.APIFormatOpenAIChatCompletion))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(reqBody)).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got code=%d body=%s", rec.Code, rec.Body.String())
	}

	// Verify OriginalModel persisted on RelayLog and RequestMetadata.
	logs := op.RelayLogStoreList(nil, nil, 1, 20)
	var foundLog *op.RelayLogOverview
	for i := range logs {
		if logs[i].RequestModelName == targetModel {
			foundLog = &logs[i]
			break
		}
	}
	if foundLog == nil {
		t.Fatalf("relay log not found for model %s", targetModel)
	}
	if foundLog.OriginalModelName != aliasModel {
		t.Fatalf("RelayLog.OriginalModelName = %q, want %q", foundLog.OriginalModelName, aliasModel)
	}
	var reqMeta model.RequestMetadata
	if err := db.GetDB().Where("request_id = ?", foundLog.ID).First(&reqMeta).Error; err != nil {
		t.Fatalf("load RequestMetadata: %v", err)
	}
	if reqMeta.OriginalModelName != aliasModel || reqMeta.RequestModelName != targetModel {
		t.Fatalf("RequestMetadata models = (orig:%q, req:%q), want (%q, %q)",
			reqMeta.OriginalModelName, reqMeta.RequestModelName, aliasModel, targetModel)
	}

	audits, err := mgr.Audit().List(context.Background(), extension.AuditFilter{RequestID: foundLog.ID, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if len(audits) == 0 {
		t.Fatal("expected audit rows for request")
	}
	for _, a := range audits {
		mu.Lock()
		seenOriginalModels[a.Hook] = a.OriginalModel
		mu.Unlock()
		if a.OriginalModel != aliasModel {
			t.Fatalf("audit hook %s OriginalModel = %q, want %q", a.Hook, a.OriginalModel, aliasModel)
		}
		if a.Hook == string(extension.HookOnOutboundRequest) {
			var fields map[string]any
			_ = json.Unmarshal([]byte(a.FieldsJSON), &fields)
			// Note: auditFieldAllowed filters arbitrary keys, so let's also check upstreamBody & response!
			_ = fields
		}
	}
	_ = stepASawTemp
	_ = stepASawHeader
	_ = stepDSawReasoning
	_ = stepDSawActionTurns
	_ = patchVersions

	// Verify Step C injected reasoning_content into the body sent to upstream (meaning Step A -> Step B -> Step C ran in order!).
	sentBody := upstreamBody.Load().(string)
	if !strings.Contains(sentBody, `"reasoning_content":""`) || !strings.Contains(sentBody, `"temperature":0.7`) {
		t.Fatalf("expected Step A temperature and Step C reasoning_content in upstream body: %s", sentBody)
	}
	sentHdrs := upstreamHeaders.Load().(http.Header)
	if sentHdrs.Get("X-Chan-Opt") != "from-channel" {
		t.Fatalf("expected Step A custom header X-Chan-Opt, got %v", sentHdrs)
	}
}

func TestM3HandlerAcquiresAPIKeyBeforeSessionAndRouteHooks(t *testing.T) {
	fixture := newRelayGatewayHarness(t, llm.APIFormatOpenAIChatCompletion, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"ok","object":"chat.completion","created":1,"model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}))
	keyRec := fixture.apiKey
	keyRec.SupportedModels = "allowed-only-model"
	if err := op.APIKeyUpdate(&keyRec, context.Background()); err != nil {
		t.Fatal(err)
	}

	mgr, extDir := setupRelayExtManager(t)
	installTempExtension(t, extDir, mgr, "hook-spy", "1.0.0", `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: hook-spy
  name: Hook Spy
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
permissions:
  - session.read
  - route.filter
hooks:
  - onSessionResolved
  - beforeRoute
`, `
defineExtension({
  hooks: {
    onSessionResolved() { return { action: "pass" }; },
    beforeRoute() { return { action: "pass" }; }
  }
});
`, []extension.Permission{extension.PermSessionRead, extension.PermRouteFilter}, true)
	if _, err := mgr.CreateBinding(context.Background(), &model.ExtensionBinding{
		ExtensionID: "hook-spy",
		ScopeType:   "global",
		Enabled:     true,
		Mode:        "enforce",
	}); err != nil {
		t.Fatal(err)
	}

	router := gin.New()
	router.POST("/v1/chat/completions", func(c *gin.Context) {
		c.Set("api_key_id", fixture.apiKey.ID)
		c.Next()
	}, Handler(llm.APIFormatOpenAIChatCompletion))
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":"hi"}]}`, fixture.requestModel)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "model not supported") {
		t.Fatalf("expected 400 model not supported, got code=%d body=%s", rec.Code, rec.Body.String())
	}
	for _, hook := range []extension.Hook{extension.HookOnSessionResolved, extension.HookBeforeRoute} {
		audits, err := mgr.Audit().List(context.Background(), extension.AuditFilter{ExtensionID: "hook-spy", Hook: string(hook), Limit: 20})
		if err != nil {
			t.Fatal(err)
		}
		if len(audits) != 0 {
			t.Fatalf("supported_models must reject before %s runs, got audits=%+v", hook, audits)
		}
	}
}

func TestM3OutboundOrderStepBThenStepCRefreshesConvBeforeStepD(t *testing.T) {
	fixture := newRelayGatewayHarness(t, llm.APIFormatOpenAIChatCompletion, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chatcmpl-ds","object":"chat.completion","created":1,"model":"deepseek-chat","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}))
	overrideJSON := `{"temperature":0.66}`
	customHeaders := []model.CustomHeader{{HeaderKey: "X-Step-A", HeaderValue: "val-a"}}
	if _, err := op.ChannelUpdate(&model.ChannelUpdateRequest{
		ID:            fixture.channel.ID,
		ParamOverride: &overrideJSON,
		CustomHeader:  &customHeaders,
	}, context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := op.GroupUpdate(&model.GroupUpdateRequest{
		ID: fixture.group.ID,
		ItemsToAdd: []model.GroupItemAddRequest{
			{ChannelID: fixture.channel.ID, ModelName: "deepseek-chat", Priority: -1, Weight: 1},
		},
	}, context.Background()); err != nil {
		t.Fatal(err)
	}

	mgr, extDir := setupRelayExtManager(t)
	installTempExtension(t, extDir, mgr, "ds-order-check", "1.0.0", `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: ds-order-check
  name: DS Order Check
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
permissions:
  - request.read.outbound
  - request.write.outbound
  - request.read.headers
  - conversation.read.outbound
  - route.filter
  - route.reject
hooks:
  - onOutboundRequest
  - beforeDispatch
`, `
defineExtension({
  hooks: {
    onOutboundRequest(ctx) {
      if (ctx.outbound.body.temperature !== 0.66) {
        return ctx.reject("step_a_missing_temp", "missing temp from step A", 400);
      }
      if (!ctx.outbound.headers || ctx.outbound.headers["x-step-a"] !== "val-a") {
        return ctx.reject("step_a_missing_header", "missing header from step A", 400);
      }
      // Rewrite messages to add assistant tool_call without reasoning_content AND 2 user messages.
      return ctx.rewriteRequest([{
        op: "replace",
        path: "/messages",
        value: [
          { role: "user", content: "u1" },
          { role: "assistant", content: "", tool_calls: [{ id: "c1", type: "function", function: { name: "fn", arguments: "{}" } }] },
          { role: "tool", tool_call_id: "c1", content: "res" },
          { role: "user", content: "u2" }
        ]
      }], "rewrite_for_step_c");
    },
    beforeDispatch(ctx) {
      const msgs = ctx.outbound && ctx.outbound.body ? ctx.outbound.body.messages : [];
      const conv = ctx.outbound && ctx.outbound.conversation ? ctx.outbound.conversation : {};
      if (!msgs[1] || !Object.prototype.hasOwnProperty.call(msgs[1], "reasoning_content")) {
        return ctx.reject("step_c_missing_reasoning", "Step C did not patch reasoning_content before beforeDispatch", 400);
      }
      if (conv.userMessages !== 2 || conv.matchedToolCalls !== 1) {
        return ctx.reject("step_c_stale_conv", "Step C did not refresh OutboundConv: user=" + conv.userMessages + " tools=" + conv.matchedToolCalls, 400);
      }
      if (!ctx.patchContext || ctx.patchContext.attemptId < 1 || ctx.patchContext.patchVersion < 2) {
        return ctx.reject("bad_patch_ctx", "unexpected patchContext", 400);
      }
      return ctx.pass();
    }
  }
});
`, []extension.Permission{
		extension.PermRequestReadOutbound,
		extension.PermRequestWriteOutbound,
		extension.PermRequestReadHeaders,
		extension.PermConversationReadOutbound,
		extension.PermRouteFilter,
		extension.PermRouteReject,
	}, true)
	if _, err := mgr.CreateBinding(context.Background(), &model.ExtensionBinding{
		ExtensionID: "ds-order-check",
		ScopeType:   "channel",
		ScopeID:     strconvItoa(fixture.channel.ID),
		Enabled:     true,
		Mode:        "enforce",
	}); err != nil {
		t.Fatal(err)
	}

	path, body := fixture.nonStreamRequest(t, llm.APIFormatOpenAIChatCompletion)
	rec, relayLog := fixture.request(t, llm.APIFormatOpenAIChatCompletion, path, body)
	if rec.Code != http.StatusOK || relayLog.State != op.RelayLogStateSuccess {
		t.Fatalf("expected Step A->B->C->D to succeed, got code=%d state=%s body=%s", rec.Code, relayLog.State, rec.Body.String())
	}
}

func TestM3SkipScopeKeyVsChannel(t *testing.T) {
	var seenAuths []string
	var mu sync.Mutex
	var primaryHits, fallbackHits atomic.Int32
	fixture := newRelayGatewayHarness(t, llm.APIFormatOpenAIChatCompletion, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		primaryHits.Add(1)
		mu.Lock()
		seenAuths = append(seenAuths, r.Header.Get("Authorization"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chatcmpl-k2","object":"chat.completion","created":1,"model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"ok-key2"},"finish_reason":"stop"}]}`)
	}))
	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fallbackHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chatcmpl-fb","object":"chat.completion","created":1,"model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"ok-fb"},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(fallback.Close)
	fixture.addFallback(t, fallback.URL)

	// Add second enabled key to primary channel.
	if _, err := op.ChannelUpdate(&model.ChannelUpdateRequest{
		ID: fixture.channel.ID,
		KeysToAdd: []model.ChannelKeyAddRequest{
			{Enabled: true, ChannelKey: "second-key-val", Remark: "key2"},
		},
	}, context.Background()); err != nil {
		t.Fatal(err)
	}
	ch, err := op.ChannelGet(fixture.channel.ID, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(ch.Keys) != 2 {
		t.Fatalf("expected 2 keys, got %d", len(ch.Keys))
	}
	firstKeyID := ch.Keys[0].ID

	mgr, extDir := setupRelayExtManager(t)
	installTempExtension(t, extDir, mgr, "key-skip-ext", "1.0.0", `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: key-skip-ext
  name: Key Skip Ext
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
permissions:
  - route.filter
  - config.read
hooks:
  - beforeDispatch
config:
  badKeyId: 0
  channelSkip: false
`, `
defineExtension({
  hooks: {
    beforeDispatch(ctx) {
      if (ctx.config.channelSkip) {
        return ctx.skip("channel_bad");
      }
      if (ctx.route && ctx.route.keyId === ctx.config.badKeyId) {
        return ctx.skipKey("key_bad");
      }
      return ctx.pass();
    }
  }
});
`, []extension.Permission{extension.PermRouteFilter, extension.PermConfigRead}, true)
	if _, err := mgr.UpdateConfig(context.Background(), "key-skip-ext", map[string]any{
		"badKeyId":    firstKeyID,
		"channelSkip": false,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.CreateBinding(context.Background(), &model.ExtensionBinding{
		ExtensionID: "key-skip-ext",
		ScopeType:   "channel",
		ScopeID:     strconvItoa(fixture.channel.ID),
		Enabled:     true,
		Mode:        "enforce",
	}); err != nil {
		t.Fatal(err)
	}

	path, body := fixture.nonStreamRequest(t, llm.APIFormatOpenAIChatCompletion)
	rec1, log1 := fixture.request(t, llm.APIFormatOpenAIChatCompletion, path, body)
	if rec1.Code != http.StatusOK || primaryHits.Load() != 1 || fallbackHits.Load() != 0 {
		t.Fatalf("expected key1 skipped and key2 succeeded on primary: code=%d primary=%d fallback=%d body=%s",
			rec1.Code, primaryHits.Load(), fallbackHits.Load(), rec1.Body.String())
	}
	mu.Lock()
	auths := append([]string(nil), seenAuths...)
	mu.Unlock()
	if len(auths) != 1 || !strings.Contains(auths[0], "second-key-val") {
		t.Fatalf("expected second-key-val used, got %v", auths)
	}
	if len(log1.Attempts) != 2 || log1.Attempts[0].Status != model.AttemptSkipped || log1.Attempts[1].Status != model.AttemptSuccess {
		t.Fatalf("unexpected attempts for key-level skip: %#v", log1.Attempts)
	}

	// Now switch to channel-level skip: must skip entire primary channel without trying key2 and hit fallback.
	if _, err := mgr.UpdateConfig(context.Background(), "key-skip-ext", map[string]any{
		"badKeyId":    firstKeyID,
		"channelSkip": true,
	}); err != nil {
		t.Fatal(err)
	}
	op.RelayLogStoreClear()
	rec2, log2 := fixture.request(t, llm.APIFormatOpenAIChatCompletion, path, body)
	if rec2.Code != http.StatusOK || primaryHits.Load() != 1 || fallbackHits.Load() != 1 {
		t.Fatalf("expected whole channel skipped and fallback used: code=%d primary=%d fallback=%d",
			rec2.Code, primaryHits.Load(), fallbackHits.Load())
	}
	if len(log2.Attempts) != 2 || log2.Attempts[0].ChannelID != fixture.channel.ID || log2.Attempts[1].ChannelID == fixture.channel.ID {
		t.Fatalf("expected primary skipped once and fallback succeeded: %#v", log2.Attempts)
	}
}

func TestM3ReserveQuotaOutboundUnavailableAndObserveMode(t *testing.T) {
	t.Run("outbound_unavailable_enforces_unknown_policy", func(t *testing.T) {
		var hits atomic.Int32
		fixture := newRelayGatewayHarness(t, llm.APIFormatOpenAIEmbedding, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"object":"list","data":[{"object":"embedding","index":0,"embedding":[0.1]}],"model":"m","usage":{"prompt_tokens":1,"total_tokens":1}}`)
		}))
		mgr, extDir := setupRelayExtManager(t)
		installTempExtension(t, extDir, mgr, "conv-quota-ext", "1.0.0", `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: conv-quota-ext
  name: Conv Quota Ext
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
permissions:
  - conversation.read.outbound
  - route.reject
hooks:
  - beforeDispatch
`, `defineExtension({ hooks: { beforeDispatch() { return { action: "pass" }; } } });`, []extension.Permission{
			extension.PermConversationReadOutbound,
			extension.PermRouteReject,
		}, true)
		if _, err := mgr.CreateBinding(context.Background(), &model.ExtensionBinding{
			ExtensionID: "conv-quota-ext",
			ScopeType:   "channel",
			ScopeID:     strconvItoa(fixture.channel.ID),
			Enabled:     true,
			Mode:        "enforce",
			QuotaJSON:   `{"scope":"upstreamAccount","accountRef":"emb-pool","maxCalls":5,"onUnknown":"reject_request"}`,
		}); err != nil {
			t.Fatal(err)
		}

		router := gin.New()
		router.POST("/v1/embeddings", func(c *gin.Context) {
			c.Set("api_key_id", fixture.apiKey.ID)
			c.Next()
		}, Handler(llm.APIFormatOpenAIEmbedding))
		req := httptest.NewRequest(http.MethodPost, "/v1/embeddings", strings.NewReader(fmt.Sprintf(`{"model":%q,"input":"hello"}`, fixture.requestModel)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Octopus-Session-ID", "sess-emb-1")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest || hits.Load() != 0 || !strings.Contains(rec.Body.String(), "context_unavailable") {
			t.Fatalf("expected context_unavailable 400 reject, got code=%d hits=%d body=%s", rec.Code, hits.Load(), rec.Body.String())
		}
		states, err := mgr.State().ListQuotaStates(context.Background(), "conv-quota-ext", "", 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(states) != 0 {
			t.Fatalf("expected no quota reserved when outbound conv unavailable, got %+v", states)
		}
	})

	t.Run("observe_mode_hypothetical_audit_readonly", func(t *testing.T) {
		var hits atomic.Int32
		fixture := newRelayGatewayHarness(t, llm.APIFormatOpenAIChatCompletion, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"chatcmpl-obs","object":"chat.completion","created":1,"model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"ok-obs"},"finish_reason":"stop"}]}`)
		}))
		mgr, _ := setupRelayExtManager(t)
		if _, err := mgr.CreateBinding(context.Background(), &model.ExtensionBinding{
			ExtensionID: "quota-only",
			ScopeType:   "channel",
			ScopeID:     strconvItoa(fixture.channel.ID),
			Enabled:     true,
			Mode:        "observe",
			QuotaJSON:   `{"scope":"upstreamAccount","accountRef":"obs-pool","maxCalls":1}`,
		}); err != nil {
			t.Fatal(err)
		}

		path, body := fixture.nonStreamRequest(t, llm.APIFormatOpenAIChatCompletion)
		send := func(sid string) *httptest.ResponseRecorder {
			router := gin.New()
			router.POST(path, func(c *gin.Context) {
				c.Set("api_key_id", fixture.apiKey.ID)
				c.Next()
			}, Handler(llm.APIFormatOpenAIChatCompletion))
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			if sid != "" {
				req.Header.Set("X-Octopus-Session-ID", sid)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			return rec
		}

		// 1) Missing session ID -> allowed through in observe mode, 0 DB quota rows, audit recorded.
		rec1 := send("")
		if rec1.Code != http.StatusOK || hits.Load() != 1 {
			t.Fatalf("observe mode must allow request without session ID: code=%d hits=%d", rec1.Code, hits.Load())
		}
		states, err := mgr.State().ListQuotaStates(context.Background(), "quota-only", "upstreamAccount:obs-pool", 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(states) != 0 {
			t.Fatalf("observe mode must not write quota state rows: %+v", states)
		}
		audits1, err := mgr.Audit().List(context.Background(), extension.AuditFilter{ExtensionID: "quota-only", Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(audits1) == 0 || audits1[0].Mode != "observe" || audits1[0].Reason != "session_identity_unknown" || audits1[0].Decision != string(extension.ActionSkipCandidate) {
			t.Fatalf("expected hypothetical observe audit for session_identity_unknown, got %+v", audits1)
		}

		// 2) Pre-seed session state at limit (1/1) -> observe mode still allows dispatch without mutating counts, and records session_limit_reached.
		rawKey := fmt.Sprintf("ak:%d:octopus:obs-sess-1", fixture.apiKey.ID)
		sessionRef := extension.ComputeSessionRef("quota-only", "upstreamAccount:obs-pool", rawKey)
		if err := db.GetDB().Create(&model.ExtensionSessionState{
			ExtensionID:  "quota-only",
			QuotaScopeID: "upstreamAccount:obs-pool",
			SessionRef:   sessionRef,
			ChargedCalls: 1,
			Status:       "active",
			CreatedAt:    time.Now().Unix(),
			UpdatedAt:    time.Now().Unix(),
		}).Error; err != nil {
			t.Fatal(err)
		}

		rec2 := send("obs-sess-1")
		if rec2.Code != http.StatusOK || hits.Load() != 2 {
			t.Fatalf("observe mode must not block on reached limit: code=%d hits=%d", rec2.Code, hits.Load())
		}
		states2, err := mgr.State().ListQuotaStates(context.Background(), "quota-only", "upstreamAccount:obs-pool", 10)
		if err != nil || len(states2) != 1 {
			t.Fatalf("expected 1 quota state row, got %+v err=%v", states2, err)
		}
		if states2[0].ChargedCalls != 1 || states2[0].ReservedCalls != 0 {
			t.Fatalf("observe mode must not increment charged or reserved calls: %+v", states2[0])
		}
		audits2, err := mgr.Audit().List(context.Background(), extension.AuditFilter{ExtensionID: "quota-only", Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(audits2) < 2 || audits2[0].Mode != "observe" || audits2[0].Reason != "session_limit_reached" || audits2[0].Decision != string(extension.ActionSkipCandidate) {
			t.Fatalf("expected hypothetical observe audit for session_limit_reached, got %+v", audits2)
		}
	})
}

func TestM3StageEGroupRankActionRetryAndMetrics(t *testing.T) {
	t.Run("group_rank_reorders_authorized_only", func(t *testing.T) {
		var order []int
		var mu sync.Mutex
		ch1Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			order = append(order, 1)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"c1","object":"chat.completion","created":1,"model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"c1"},"finish_reason":"stop"}]}`)
		}))
		t.Cleanup(ch1Srv.Close)

		fixture := newRelayGatewayHarness(t, llm.APIFormatOpenAIChatCompletion, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			order = append(order, 0)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"c0","object":"chat.completion","created":1,"model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"c0"},"finish_reason":"stop"}]}`)
		}))
		_ = ch1Srv
		ch2 := fixture.addFallback(t, ch1Srv.URL)

		mgr, extDir := setupRelayExtManager(t)
		installTempExtension(t, extDir, mgr, "rank-ext", "1.0.0", `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: rank-ext
  name: Rank Ext
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
providers:
  - point: group.rank
    function: rankGroup
`, fmt.Sprintf(`
defineExtension({
  providers: {
    rankGroup(ctx) {
      return { order: [%d, 999999, %d] };
    }
  }
});
`, ch2.ID, fixture.channel.ID), nil, true)

		path, body := fixture.nonStreamRequest(t, llm.APIFormatOpenAIChatCompletion)
		rec, _ := fixture.request(t, llm.APIFormatOpenAIChatCompletion, path, body)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d body=%s", rec.Code, rec.Body.String())
		}
		mu.Lock()
		gotOrder := append([]int(nil), order...)
		mu.Unlock()
		if len(gotOrder) != 1 || gotOrder[0] != 1 {
			t.Fatalf("expected ch2 (index 1) tried first via group.rank, got order=%v", gotOrder)
		}
	})

	t.Run("action_retry_inplace_and_429_skip_and_metrics", func(t *testing.T) {
		var attempts atomic.Int32
		var mode string // "500_then_ok", "429_key1_then_key2", "always_500"
		var seenKeys []string
		var mu sync.Mutex
		fixture := newRelayGatewayHarness(t, llm.APIFormatOpenAIChatCompletion, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := attempts.Add(1)
			mu.Lock()
			seenKeys = append(seenKeys, r.Header.Get("Authorization"))
			curMode := mode
			mu.Unlock()

			w.Header().Set("Content-Type", "application/json")
			switch curMode {
			case "500_then_ok":
				if n == 1 {
					w.WriteHeader(http.StatusInternalServerError)
					_, _ = io.WriteString(w, `{"error":{"message":"transient","type":"server_error"}}`)
					return
				}
				_, _ = io.WriteString(w, `{"id":"ok-retry","object":"chat.completion","created":1,"model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"recovered"},"finish_reason":"stop"}]}`)
			case "429_key1_then_key2":
				if strings.Contains(r.Header.Get("Authorization"), "fixture-only") {
					w.WriteHeader(http.StatusTooManyRequests)
					_, _ = io.WriteString(w, `{"error":{"message":"rate limit","type":"rate_limit_error"}}`)
					return
				}
				_, _ = io.WriteString(w, `{"id":"ok-key2","object":"chat.completion","created":1,"model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"ok-k2"},"finish_reason":"stop"}]}`)
			case "always_500":
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = io.WriteString(w, `{"error":{"message":"always fail","type":"server_error"}}`)
			}
		}))

		mgr, extDir := setupRelayExtManager(t)
		installTempExtension(t, extDir, mgr, "retry-ext", "1.0.0", `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: retry-ext
  name: Retry Ext
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
hooks:
  - onError
`, `
defineExtension({
  hooks: {
    onError(ctx) {
      if (ctx.error && !ctx.error.responseCommitted) {
        return { action: "retry", reason: "retry_upstream" };
      }
      return { action: "pass" };
    }
  }
});
`, nil, true)
		if _, err := mgr.CreateBinding(context.Background(), &model.ExtensionBinding{
			ExtensionID: "retry-ext",
			ScopeType:   "channel",
			ScopeID:     strconvItoa(fixture.channel.ID),
			Enabled:     true,
			Mode:        "enforce",
			QuotaJSON:   `{"scope":"upstreamAccount","accountRef":"retry-pool","maxCalls":10}`,
		}); err != nil {
			t.Fatal(err)
		}

		path, body := fixture.nonStreamRequest(t, llm.APIFormatOpenAIChatCompletion)
		send := func(sid string) *httptest.ResponseRecorder {
			router := gin.New()
			router.POST(path, func(c *gin.Context) {
				c.Set("api_key_id", fixture.apiKey.ID)
				c.Next()
			}, Handler(llm.APIFormatOpenAIChatCompletion))
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Octopus-Session-ID", sid)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			return rec
		}

		// Subcase A: transient 500 -> ActionRetry retries same key in-place and succeeds on 2nd attempt.
		mu.Lock()
		mode = "500_then_ok"
		seenKeys = nil
		mu.Unlock()
		attempts.Store(0)
		recA := send("sess-retry-a")
		if recA.Code != http.StatusOK || attempts.Load() != 2 {
			t.Fatalf("expected 200 after 1 inplace ActionRetry (2 hits), got code=%d hits=%d body=%s", recA.Code, attempts.Load(), recA.Body.String())
		}
		snap := mgr.MetricsSnapshot()
		if snap.Route.Evaluations < 1 || snap.Route.Exhausted != 0 {
			t.Fatalf("unexpected route metrics after success: %+v", snap.Route)
		}
		if snap.Quota.UpstreamDiscrepancyCount < 1 {
			t.Fatalf("expected quota discrepancy recorded when charged call failed, got %+v", snap.Quota)
		}

		// Subcase B: 429 on key1 -> ActionRetry must NOT retry key1 in-place (cooling down); advances to key2.
		if _, err := op.ChannelUpdate(&model.ChannelUpdateRequest{
			ID: fixture.channel.ID,
			KeysToAdd: []model.ChannelKeyAddRequest{
				{Enabled: true, ChannelKey: "retry-key-2", Remark: "k2"},
			},
		}, context.Background()); err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		mode = "429_key1_then_key2"
		seenKeys = nil
		mu.Unlock()
		attempts.Store(0)
		op.RelayLogStoreClear()
		recB := send("sess-retry-b")
		if recB.Code != http.StatusOK || attempts.Load() != 2 {
			t.Fatalf("expected 429 key1 to advance to key2 without retrying key1, got code=%d hits=%d body=%s", recB.Code, attempts.Load(), recB.Body.String())
		}
		mu.Lock()
		keysB := append([]string(nil), seenKeys...)
		mu.Unlock()
		if len(keysB) != 2 || !strings.Contains(keysB[0], "fixture-only") || !strings.Contains(keysB[1], "retry-key-2") {
			t.Fatalf("expected [fixture-only, retry-key-2], got %v", keysB)
		}

		// Subcase C: always 500 with 2 keys -> bounded by maxExtensionErrorRetries=2 and per-selection=1, then RouteExhausted increments.
		mu.Lock()
		mode = "always_500"
		seenKeys = nil
		mu.Unlock()
		attempts.Store(0)
		op.RelayLogStoreClear()
		recC := send("sess-retry-c")
		if recC.Code != http.StatusInternalServerError {
			t.Fatalf("expected 500 after bounded retries exhausted, got code=%d body=%s", recC.Code, recC.Body.String())
		}
		// 2 keys, each allowed at most 1 extension retry, capped at 2 total extension retries => 2 initial + 2 retries = 4 upstream hits.
		if attempts.Load() != 4 {
			t.Fatalf("expected bounded 4 total upstream attempts (2 keys + max 2 extension retries), got %d", attempts.Load())
		}
		snapAfter := mgr.MetricsSnapshot()
		if snapAfter.Route.Exhausted < 1 {
			t.Fatalf("expected Route.Exhausted >= 1 after all candidates failed, got %+v", snapAfter.Route)
		}
	})
}

func TestM3StandaloneRoutingPolicyEndToEnd(t *testing.T) {
	var primaryHits, fallbackHits atomic.Int32
	fixture := newRelayGatewayHarness(t, llm.APIFormatOpenAIResponse, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		primaryHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"resp_pol_ok","object":"response","status":"completed","model":"m","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok-primary"}]}],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`)
	}))
	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fallbackHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chatcmpl-pol-fb","object":"chat.completion","created":1,"model":"fb","choices":[{"index":0,"message":{"role":"assistant","content":"ok-fallback"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	}))
	t.Cleanup(fallback.Close)
	fixture.addFallback(t, fallback.URL)

	// Zero JS extensions and zero ExtensionBindings; only standalone RoutingPolicy.
	mgr, _ := setupRelayExtManager(t)
	buildPolicyYAML := func(beforeMin string) string {
		return fmt.Sprintf(`
apiVersion: octopus.extension/v1
kind: RoutingPolicy
metadata:
  id: e2e-routing-policy
  version: 1
  name: E2E Standalone Policy
  enabled: true
  priority: 10
match:
  channel_ids: [%d]
session:
  identity: header:X-Octopus-Session-ID
  minTurns: 2
  maxTurns: 4
  minUserMessages: 1
  requireToolCalls: true
decision:
  before_min: %s
  at_max: skip_candidate
  unknown: skip_candidate
`, fixture.channel.ID, beforeMin)
	}

	ctx := context.Background()
	savedPolicy, err := mgr.UpsertRoutingPolicy(ctx, extension.RoutingPolicyUpsertInput{
		PolicyYAML: buildPolicyYAML("reject_request"),
	})
	if err != nil {
		t.Fatalf("UpsertRoutingPolicy: %v", err)
	}

	send := func(body, sid string) *httptest.ResponseRecorder {
		router := gin.New()
		router.POST("/v1/responses", func(c *gin.Context) {
			c.Set("api_key_id", fixture.apiKey.ID)
			c.Next()
		}, Handler(llm.APIFormatOpenAIResponse))
		reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body)).WithContext(reqCtx)
		req.Header.Set("Content-Type", "application/json")
		if sid != "" {
			req.Header.Set("X-Octopus-Session-ID", sid)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	// 1) reject_request: 1 action turn (< minTurns=2) -> 429, 0 upstream hits on both primary and fallback.
	shortBody := buildSynthResponsesBody(fixture.requestModel, 1, 1, 0, true)
	recReject := send(shortBody, "sess-pol-1")
	if recReject.Code != http.StatusTooManyRequests || primaryHits.Load() != 0 || fallbackHits.Load() != 0 {
		t.Fatalf("expected 429 reject with 0 upstream hits, got code=%d primary=%d fallback=%d body=%s",
			recReject.Code, primaryHits.Load(), fallbackHits.Load(), recReject.Body.String())
	}
	auditsReject, err := mgr.Audit().List(ctx, extension.AuditFilter{ExtensionID: "policy:e2e-routing-policy", Limit: 5})
	if err != nil || len(auditsReject) == 0 {
		t.Fatalf("expected policy audit record on reject, got audits=%+v err=%v", auditsReject, err)
	}
	aRej := auditsReject[0]
	if aRej.Hook != string(extension.HookBeforeDispatch) || aRej.Decision != string(extension.ActionRejectRequest) ||
		aRej.Reason != "policy_before_min" || aRej.CandidateID == "" {
		t.Fatalf("unexpected reject policy audit: %+v", aRej)
	}
	var rejFields map[string]any
	if err := json.Unmarshal([]byte(aRej.FieldsJSON), &rejFields); err != nil {
		t.Fatalf("unmarshal reject FieldsJSON %q: %v", aRej.FieldsJSON, err)
	}
	if rejFields["assistantActionTurns"] != float64(1) || rejFields["userMessages"] != float64(1) {
		t.Fatalf("unexpected reject FieldsJSON: %+v", rejFields)
	}

	// 2) skip_candidate: update policy before_min -> skip_candidate, same shortBody skips primary and succeeds on fallback.
	rev := savedPolicy.Revision
	if _, err := mgr.UpsertRoutingPolicy(ctx, extension.RoutingPolicyUpsertInput{
		ExpectedRevision: &rev,
		PolicyYAML:       buildPolicyYAML("skip_candidate"),
	}); err != nil {
		t.Fatalf("update RoutingPolicy: %v", err)
	}
	op.RelayLogStoreClear()
	recSkip := send(shortBody, "sess-pol-2")
	if recSkip.Code != http.StatusOK || primaryHits.Load() != 0 || fallbackHits.Load() != 1 {
		t.Fatalf("expected primary skipped and fallback 200, got code=%d primary=%d fallback=%d body=%s",
			recSkip.Code, primaryHits.Load(), fallbackHits.Load(), recSkip.Body.String())
	}
	auditsSkip, err := mgr.Audit().List(ctx, extension.AuditFilter{ExtensionID: "policy:e2e-routing-policy", Decision: string(extension.ActionSkipCandidate), Limit: 5})
	if err != nil || len(auditsSkip) == 0 {
		t.Fatalf("expected skip_candidate policy audit, got audits=%+v err=%v", auditsSkip, err)
	}
	if auditsSkip[0].Reason != "policy_before_min" || auditsSkip[0].CandidateID == "" || auditsSkip[0].FieldsJSON == "" {
		t.Fatalf("unexpected skip policy audit: %+v", auditsSkip[0])
	}

	// 3) pass: 2 action turns with tool pair and session header -> hits primary and correlates DispatchID.
	op.RelayLogStoreClear()
	passBody := buildSynthResponsesBody(fixture.requestModel, 1, 2, 0, true)
	recPass := send(passBody, "sess-pol-3")
	if recPass.Code != http.StatusOK || primaryHits.Load() != 1 || fallbackHits.Load() != 1 {
		t.Fatalf("expected primary 200 pass, got code=%d primary=%d fallback=%d body=%s",
			recPass.Code, primaryHits.Load(), fallbackHits.Load(), recPass.Body.String())
	}
	auditsPass, err := mgr.Audit().List(ctx, extension.AuditFilter{ExtensionID: "policy:e2e-routing-policy", Decision: string(extension.ActionPass), Limit: 5})
	if err != nil || len(auditsPass) == 0 {
		t.Fatalf("expected pass policy audit, got audits=%+v err=%v", auditsPass, err)
	}
	aPass := auditsPass[0]
	if aPass.Reason != "policy_pass" || aPass.CandidateID == "" || aPass.DispatchID == "" {
		t.Fatalf("expected correlated CandidateID and DispatchID on pass policy audit, got %+v", aPass)
	}
	var passFields map[string]any
	if err := json.Unmarshal([]byte(aPass.FieldsJSON), &passFields); err != nil {
		t.Fatalf("unmarshal pass FieldsJSON %q: %v", aPass.FieldsJSON, err)
	}
	if passFields["assistantActionTurns"] != float64(2) || passFields["matchedToolCalls"] != float64(1) {
		t.Fatalf("unexpected pass FieldsJSON: %+v", passFields)
	}
}

func TestM3LiveChannelDeleteRecreateSameIDGenerationIsolation(t *testing.T) {
	var upstreamHits atomic.Int32
	fixture := newRelayGatewayHarness(t, llm.APIFormatOpenAIChatCompletion, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chatcmpl-gen-iso","object":"chat.completion","created":1,"model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"ok-new-channel"},"finish_reason":"stop"}]}`)
	}))

	mgr, extDir := setupRelayExtManager(t)
	installTempExtension(t, extDir, mgr, "gen-iso-guard", "1.0.0", `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: gen-iso-guard
  name: Generation Isolation Guard
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
permissions:
  - route.reject
hooks:
  - beforeDispatch
`, `
defineExtension({
  hooks: {
    beforeDispatch(ctx) {
      return ctx.reject("old_channel_blocked", "blocked old channel", 429);
    }
  }
});
`, []extension.Permission{extension.PermRouteReject}, true)

	ctx := context.Background()
	oldID := fixture.channel.ID
	oldGen := fixture.channel.Generation
	if _, err := mgr.CreateBinding(ctx, &model.ExtensionBinding{
		ExtensionID: "gen-iso-guard",
		ScopeType:   "channel",
		ScopeID:     strconvItoa(oldID),
		Enabled:     true,
		Required:    false,
		Mode:        "enforce",
		OnMismatch:  "reject_request",
	}); err != nil {
		t.Fatalf("CreateBinding: %v", err)
	}

	path, body := fixture.nonStreamRequest(t, llm.APIFormatOpenAIChatCompletion)
	send := func() *httptest.ResponseRecorder {
		router := gin.New()
		router.POST(path, func(c *gin.Context) {
			c.Set("api_key_id", fixture.apiKey.ID)
			c.Next()
		}, Handler(llm.APIFormatOpenAIChatCompletion))
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	// 1) Old channel must be rejected by the bound extension.
	recOld := send()
	if recOld.Code != http.StatusTooManyRequests || upstreamHits.Load() != 0 {
		t.Fatalf("expected old channel rejected 429 with 0 upstream hits, got code=%d hits=%d body=%s",
			recOld.Code, upstreamHits.Load(), recOld.Body.String())
	}

	// 2) Delete old channel and recreate with the SAME numeric ID without manually calling mgr.Reload().
	if err := op.ChannelDel(oldID, ctx); err != nil {
		t.Fatalf("ChannelDel(%d): %v", oldID, err)
	}
	recreated := model.Channel{
		ID:       oldID,
		Name:     fixture.requestModel + "-recreated",
		Type:     llm.APIFormatOpenAIChatCompletion,
		Enabled:  true,
		BaseUrls: []model.BaseUrl{{URL: fixture.upstream.URL}},
		Keys:     []model.ChannelKey{{Enabled: true, ChannelKey: "fixture-recreated-key"}},
	}
	if err := op.ChannelCreate(&recreated, ctx); err != nil {
		t.Fatalf("ChannelCreate(ID=%d): %v", oldID, err)
	}
	if recreated.ID != oldID || recreated.Generation == oldGen {
		t.Fatalf("expected same ID %d and new Generation != %d, got ID=%d Gen=%d", oldID, oldGen, recreated.ID, recreated.Generation)
	}
	if _, err := op.GroupUpdate(&model.GroupUpdateRequest{
		ID: fixture.group.ID,
		ItemsToAdd: []model.GroupItemAddRequest{
			{ChannelID: recreated.ID, ModelName: fixture.requestModel},
		},
	}, ctx); err != nil {
		t.Fatalf("GroupUpdate re-add channel: %v", err)
	}

	// 3) Live request through relay.Handler must succeed 200 without matching the stale binding.
	op.RelayLogStoreClear()
	recNew := send()
	if recNew.Code != http.StatusOK || upstreamHits.Load() != 1 {
		t.Fatalf("recreated channel with same numeric ID must bypass stale binding and return 200: code=%d hits=%d body=%s",
			recNew.Code, upstreamHits.Load(), recNew.Body.String())
	}
}
