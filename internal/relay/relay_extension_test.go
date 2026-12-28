package relay

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bestruirui/octopus/internal/db"
	"github.com/bestruirui/octopus/internal/extension"
	"github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/op"
	"github.com/gin-gonic/gin"
	"github.com/looplj/axonhub/llm"
)

func installTempExtension(t *testing.T, extDir string, mgr *extension.Manager, id, version, manifest, script string, perms []extension.Permission, enable bool) *model.Extension {
	t.Helper()
	pkgDir := filepath.Join(extDir, id, version)
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "manifest.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "main.js"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	ext, err := mgr.Install(context.Background(), extension.InstallInput{
		ID:                 id,
		Version:            version,
		GrantedPermissions: perms,
		Enable:             enable,
	})
	if err != nil {
		t.Fatalf("install %s@%s failed: %v", id, version, err)
	}
	return ext
}

func setupRelayExtManager(t *testing.T) (*extension.Manager, string) {
	t.Helper()
	dir := t.TempDir()
	mgr, err := extension.NewManager(context.Background(), extension.Options{
		Dir: dir,
		DB:  db.GetDB(),
	})
	if err != nil {
		t.Fatalf("create extension manager: %v", err)
	}
	extension.SetDefaultManager(mgr)
	t.Cleanup(func() {
		extension.SetDefaultManager(nil)
	})
	return mgr, dir
}

func TestRelayExtensionOutboundPatchIsolationAndSkipFallback(t *testing.T) {
	var primaryHits, fallbackHits atomic.Int32
	var primaryBody, fallbackBody atomic.Value

	fixture := newRelayGatewayHarness(t, llm.APIFormatOpenAIChatCompletion, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		primaryHits.Add(1)
		b, _ := io.ReadAll(r.Body)
		primaryBody.Store(string(b))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"message":"primary test fail","type":"invalid_request_error"}}`)
	}))
	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fallbackHits.Add(1)
		b, _ := io.ReadAll(r.Body)
		fallbackBody.Store(string(b))
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chatcmpl-fb","object":"chat.completion","created":1,"model":"fb","choices":[{"index":0,"message":{"role":"assistant","content":"ok-fallback"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	}))
	t.Cleanup(fallback.Close)
	fbChannel := fixture.addFallback(t, fallback.URL)

	mgr, extDir := setupRelayExtManager(t)
	manifest := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: patch-primary
  name: Patch Primary
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
permissions:
  - request.read.outbound
  - request.write.outbound
hooks:
  - onOutboundRequest
`
	script := `
defineExtension({
  hooks: {
    onOutboundRequest(ctx) {
      return ctx.rewriteRequest([{ op: 'add', path: '/primary_only_flag', value: true }], 'compat_flag')
    }
  }
})
`
	installTempExtension(t, extDir, mgr, "patch-primary", "1.0.0", manifest, script, []extension.Permission{
		extension.PermRequestReadOutbound,
		extension.PermRequestWriteOutbound,
	}, true)
	if _, err := mgr.CreateBinding(context.Background(), &model.ExtensionBinding{
		ExtensionID: "patch-primary",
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
		t.Fatalf("expected fallback success, got code=%d state=%s err=%s", recorder.Code, relayLog.State, relayLog.Error)
	}
	if primaryHits.Load() != 1 || fallbackHits.Load() != 1 {
		t.Fatalf("unexpected hits: primary=%d fallback=%d", primaryHits.Load(), fallbackHits.Load())
	}
	pBody := primaryBody.Load().(string)
	fBody := fallbackBody.Load().(string)
	if !strings.Contains(pBody, `"primary_only_flag":true`) {
		t.Fatalf("primary did not receive patched field: %s", pBody)
	}
	if strings.Contains(fBody, "primary_only_flag") {
		t.Fatalf("primary patch leaked into fallback channel %d: %s", fbChannel.ID, fBody)
	}
}

func TestRelayExtensionBeforeDispatchSkipAndRequiredFailClosed(t *testing.T) {
	var primaryHits, fallbackHits atomic.Int32
	fixture := newRelayGatewayHarness(t, llm.APIFormatOpenAIChatCompletion, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		primaryHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fallbackHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chatcmpl-fb2","object":"chat.completion","created":1,"model":"fb","choices":[{"index":0,"message":{"role":"assistant","content":"ok-after-skip"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	}))
	t.Cleanup(fallback.Close)
	fixture.addFallback(t, fallback.URL)

	mgr, extDir := setupRelayExtManager(t)
	manifest := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: gate-skip
  name: Gate Skip
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
permissions:
  - route.filter
hooks:
  - beforeDispatch
`
	script := `
defineExtension({
  hooks: {
    beforeDispatch(ctx) {
      return ctx.skip('policy_blocked', { check: true })
    }
  }
})
`
	installTempExtension(t, extDir, mgr, "gate-skip", "1.0.0", manifest, script, []extension.Permission{extension.PermRouteFilter}, true)
	if _, err := mgr.CreateBinding(context.Background(), &model.ExtensionBinding{
		ExtensionID: "gate-skip",
		ScopeType:   "channel",
		ScopeID:     strconvItoa(fixture.channel.ID),
		Enabled:     true,
		Required:    true,
		Mode:        "enforce",
	}); err != nil {
		t.Fatal(err)
	}

	beforeStats := op.StatsChannelGet(fixture.channel.ID)
	path, body := fixture.nonStreamRequest(t, llm.APIFormatOpenAIChatCompletion)
	recorder, relayLog := fixture.request(t, llm.APIFormatOpenAIChatCompletion, path, body)
	if recorder.Code != http.StatusOK || primaryHits.Load() != 0 || fallbackHits.Load() != 1 {
		t.Fatalf("expected primary skipped with 0 HTTP hits and fallback success: code=%d primary=%d fallback=%d", recorder.Code, primaryHits.Load(), fallbackHits.Load())
	}
	if len(relayLog.Attempts) < 2 || relayLog.Attempts[0].Status != model.AttemptSkipped || relayLog.Attempts[0].ExtensionDecision == nil || relayLog.Attempts[0].ExtensionDecision.Reason != "policy_blocked" {
		t.Fatalf("unexpected attempt decision log: %#v", relayLog.Attempts)
	}
	afterStats := op.StatsChannelGet(fixture.channel.ID)
	if afterStats.RequestFailed != beforeStats.RequestFailed {
		t.Fatalf("extension skip must not record channel failure: before=%+v after=%+v", beforeStats, afterStats)
	}

	// 停用扩展后，required 绑定必须继续 fail-closed 跳过受保护渠道。
	if _, err := mgr.SetEnabled(context.Background(), "gate-skip", false); err != nil {
		t.Fatal(err)
	}
	op.RelayLogStoreClear()
	fallbackHits.Store(0)
	recorder2, relayLog2 := fixture.request(t, llm.APIFormatOpenAIChatCompletion, path, body)
	if recorder2.Code != http.StatusOK || primaryHits.Load() != 0 || fallbackHits.Load() != 1 {
		t.Fatalf("disabled required extension must still block primary: code=%d primary=%d fallback=%d", recorder2.Code, primaryHits.Load(), fallbackHits.Load())
	}
	if relayLog2.Attempts[0].Status != model.AttemptSkipped || relayLog2.Attempts[0].ExtensionDecision == nil {
		t.Fatalf("expected skipped decision for disabled required extension: %#v", relayLog2.Attempts)
	}
}

func TestRelayExtensionDisabledStartupAndRecovery(t *testing.T) {
	var hits atomic.Int32
	fixture := newRelayGatewayHarness(t, llm.APIFormatOpenAIChatCompletion, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chatcmpl-gate","object":"chat.completion","created":1,"model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	}))
	dir := t.TempDir()
	ctx := context.Background()
	const id = "required-gate"
	start := func(disabled bool) *extension.Manager {
		t.Helper()
		mgr, err := extension.Init(ctx, extension.Options{Dir: dir, DB: db.GetDB(), DisableExtensions: disabled})
		if err != nil {
			t.Fatal(err)
		}
		return mgr
	}
	t.Cleanup(func() { _ = extension.Close() })
	mgr := start(false)
	installTempExtension(t, dir, mgr, id, "1.0.0", `apiVersion: octopus.extension/v1
kind: Extension
metadata: {id: required-gate, name: Required Gate, version: 1.0.0}
runtime: {type: javascript, entrypoint: main.js}
permissions: [route.reject]
hooks: [beforeDispatch]
`, `defineExtension({hooks:{beforeDispatch(ctx){return ctx.pass()}}})`, []extension.Permission{extension.PermRouteReject}, true)
	if _, err := mgr.CreateBinding(ctx, &model.ExtensionBinding{ExtensionID: id, ScopeType: "channel", ScopeID: strconvItoa(fixture.channel.ID), Enabled: true, Required: true, Mode: "enforce", OnMismatch: "reject_request"}); err != nil {
		t.Fatal(err)
	}
	path, body := fixture.nonStreamRequest(t, llm.APIFormatOpenAIChatCompletion)
	for _, disabled := range []bool{true, false} {
		if err := extension.Close(); err != nil {
			t.Fatal(err)
		}
		start(disabled)
		op.RelayLogStoreClear()
		resp, _ := fixture.request(t, llm.APIFormatOpenAIChatCompletion, path, body)
		if disabled && (resp.Code != http.StatusServiceUnavailable || hits.Load() != 0 || !strings.Contains(resp.Body.String(), "extensions_globally_disabled")) {
			t.Fatalf("disabled: status=%d hits=%d body=%s", resp.Code, hits.Load(), resp.Body.String())
		}
		if !disabled && (resp.Code != http.StatusOK || hits.Load() != 1) {
			t.Fatalf("recovered: status=%d hits=%d", resp.Code, hits.Load())
		}
	}
}

func TestRelayExtensionStrictRejectAndQuotaLimit(t *testing.T) {
	var hits atomic.Int32
	fixture := newRelayGatewayHarness(t, llm.APIFormatOpenAIChatCompletion, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chatcmpl-q","object":"chat.completion","created":1,"model":"q","choices":[{"index":0,"message":{"role":"assistant","content":"ok-quota"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	}))
	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("strict reject must not fall back to secondary channel")
	}))
	t.Cleanup(fallback.Close)
	fixture.addFallback(t, fallback.URL)

	mgr, _ := setupRelayExtManager(t)
	// 同一账本先命中较宽松的全局上限，再命中渠道上限；另一个账号独立计数。
	for _, quota := range []string{
		`{"scope":"upstreamAccount","accountRef":"test-pool","maxCalls":100}`,
		`{"scope":"upstreamAccount","accountRef":"other-pool","maxCalls":3,"onUnknown":"reject_request"}`,
	} {
		if _, err := mgr.CreateBinding(context.Background(), &model.ExtensionBinding{
			ExtensionID: "quota-only",
			ScopeType:   "global",
			Enabled:     true,
			Mode:        "enforce",
			QuotaJSON:   quota,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := mgr.CreateBinding(context.Background(), &model.ExtensionBinding{
		ExtensionID: "quota-only",
		ScopeType:   "channel",
		ScopeID:     strconvItoa(fixture.channel.ID),
		Enabled:     true,
		Required:    false,
		Mode:        "enforce",
		OnMismatch:  "reject_request",
		QuotaJSON:   `{"scope":"upstreamAccount","accountRef":"test-pool","maxCalls":1,"onUnknown":"reject_request"}`,
	}); err != nil {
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

	// 缺失会话 ID 时严格模式直接拒绝。
	recUnknown := sendWithSession("")
	if recUnknown.Code != http.StatusBadRequest || hits.Load() != 0 {
		t.Errorf("missing session id should reject 400: code=%d hits=%d body=%s", recUnknown.Code, hits.Load(), recUnknown.Body.String())
	}

	// 第 1 次成功发送并消耗唯一额度。
	rec1 := sendWithSession("sess-quota-1")
	if rec1.Code != http.StatusOK || hits.Load() != 1 {
		t.Fatalf("1st call failed: code=%d hits=%d body=%s", rec1.Code, hits.Load(), rec1.Body.String())
	}

	// 第 2 次到达上限且 on_mismatch=reject_request，直接返回 429 且不回退备用渠道。
	rec2 := sendWithSession("sess-quota-1")
	if rec2.Code != http.StatusTooManyRequests || hits.Load() != 1 {
		t.Fatalf("2nd call must reject 429 without fallback: code=%d hits=%d body=%s", rec2.Code, hits.Load(), rec2.Body.String())
	}
	var errResp map[string]any
	if err := json.Unmarshal(rec2.Body.Bytes(), &errResp); err != nil {
		t.Fatal(err)
	}
	if errObj, _ := errResp["error"].(map[string]any); errObj["type"] != "session_limit_reached" {
		t.Fatalf("unexpected error envelope: %s", rec2.Body.String())
	}
	states, err := mgr.State().ListQuotaStates(context.Background(), "quota-only", "", 10)
	if err != nil || len(states) != 2 {
		t.Fatalf("expected two independent ledgers: states=%+v err=%v", states, err)
	}
	for _, state := range states {
		if state.ReservedCalls != 0 || state.ChargedCalls != 1 || state.CompletedCalls != 1 {
			t.Fatalf("each ledger must count the single dispatch once: %+v", state)
		}
	}
}

func TestRelayQuotaChargeFailureRollsBackBatch(t *testing.T) {
	for _, tc := range []struct{ name, faultSQL string }{
		{"expired", `UPDATE extension_quota_reservations SET lease_expires_at = 0 WHERE dispatch_id = 'second'`},
		{"counter_error", `CREATE TRIGGER fail_second BEFORE UPDATE OF charged_calls ON extension_session_state
			WHEN OLD.quota_scope_id = 'second' BEGIN SELECT RAISE(ABORT, 'counter update failed'); END`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			fixture := newRelayGatewayHarness(t, llm.APIFormatOpenAIChatCompletion, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
			}))
			mgr, _ := setupRelayExtManager(t)
			ctx := context.Background()
			attempt := &relayAttempt{relayRun: &relayRun{extManager: mgr, metrics: &RelayMetrics{}}}
			for _, id := range []string{"first", "second"} {
				lease, ok, err := mgr.State().ReserveQuota(ctx, extension.ReserveQuotaInput{
					ExtensionID: "guard", QuotaScopeID: id, SessionRef: "session", MaxCalls: 1, DispatchID: id,
				})
				if err != nil || !ok {
					t.Fatalf("reserve %s: ok=%v err=%v", id, ok, err)
				}
				attempt.quotaLeases = append(attempt.quotaLeases, lease)
			}
			if err := db.GetDB().Exec(tc.faultSQL).Error; err != nil {
				t.Fatal(err)
			}
			transport := relayStatusTransport{base: fixture.upstream.Client().Transport, statusCode: &attempt.upstreamStatusCode, debugAttempt: attempt}
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, fixture.upstream.URL, nil)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := transport.RoundTrip(req)
			if resp != nil {
				resp.Body.Close()
			}
			if err == nil || hits.Load() != 0 || attempt.quotaCharged {
				t.Fatalf("failed charge must prevent dispatch: err=%v hits=%d charged=%v", err, hits.Load(), attempt.quotaCharged)
			}
			for _, lease := range attempt.quotaLeases {
				if lease.Charged {
					t.Errorf("lease %s marked charged after batch failure", lease.DispatchID)
				}
			}
			attempt.finalizeQuotaLeases(ctx, err)
			states, err := mgr.State().ListQuotaStates(ctx, "guard", "", 10)
			if err != nil || len(states) != 2 {
				t.Fatalf("read quota states: states=%+v err=%v", states, err)
			}
			for _, state := range states {
				if state.ReservedCalls != 0 || state.ChargedCalls != 0 {
					t.Errorf("unsent request consumed quota: %+v", state)
				}
			}
		})
	}
}

func TestRelayExtensionBeforeOutboundTransformIsolation(t *testing.T) {
	var primaryHits, fallbackHits atomic.Int32
	var primaryBody, fallbackBody atomic.Value

	fixture := newRelayGatewayHarness(t, llm.APIFormatOpenAIChatCompletion, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		primaryHits.Add(1)
		b, _ := io.ReadAll(r.Body)
		primaryBody.Store(string(b))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"message":"primary fail","type":"invalid_request_error"}}`)
	}))
	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fallbackHits.Add(1)
		b, _ := io.ReadAll(r.Body)
		fallbackBody.Store(string(b))
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chatcmpl-tf","object":"chat.completion","created":1,"model":"fb","choices":[{"index":0,"message":{"role":"assistant","content":"ok-tf"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	}))
	t.Cleanup(fallback.Close)
	fixture.addFallback(t, fallback.URL)

	mgr, extDir := setupRelayExtManager(t)
	manifest := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: transform-primary
  name: Transform Primary
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
permissions:
  - request.read.normalized
  - request.write.normalized
hooks:
  - beforeOutboundTransform
`
	script := `
defineExtension({
  hooks: {
    beforeOutboundTransform() {
      return {
        action: 'rewrite_request',
        reason: 'primary_temp',
        patch: [{ op: 'add', path: '/temperature', value: 0.123 }]
      }
    }
  }
})
`
	installTempExtension(t, extDir, mgr, "transform-primary", "1.0.0", manifest, script, []extension.Permission{
		extension.PermRequestReadNormalized,
		extension.PermRequestWriteNormalized,
	}, true)
	if _, err := mgr.CreateBinding(context.Background(), &model.ExtensionBinding{
		ExtensionID: "transform-primary",
		ScopeType:   "channel",
		ScopeID:     strconvItoa(fixture.channel.ID),
		Enabled:     true,
		Mode:        "enforce",
	}); err != nil {
		t.Fatal(err)
	}

	path, body := fixture.nonStreamRequest(t, llm.APIFormatOpenAIChatCompletion)
	rec, _ := fixture.request(t, llm.APIFormatOpenAIChatCompletion, path, body)
	if rec.Code != http.StatusOK || primaryHits.Load() != 1 || fallbackHits.Load() != 1 {
		t.Fatalf("unexpected status/hits: code=%d p=%d f=%d", rec.Code, primaryHits.Load(), fallbackHits.Load())
	}
	pBody := primaryBody.Load().(string)
	fBody := fallbackBody.Load().(string)
	if !strings.Contains(pBody, "0.123") {
		t.Fatalf("primary did not receive transformed temperature: %s", pBody)
	}
	if strings.Contains(fBody, "0.123") {
		t.Fatalf("primary beforeOutboundTransform leaked to fallback channel: %s", fBody)
	}
}

func TestRelayExtensionHotReloadPinning(t *testing.T) {
	inFlightEntered := make(chan struct{})
	releaseInFlight := make(chan struct{})
	var reqNum atomic.Int32
	bodies := make(chan string, 4)

	fixture := newRelayGatewayHarness(t, llm.APIFormatOpenAIChatCompletion, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies <- string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chatcmpl-pin","object":"chat.completion","created":1,"model":"p","choices":[{"index":0,"message":{"role":"assistant","content":"ok-pin"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	}))
	mgr, extDir := setupRelayExtManager(t)
	manifest := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: pin-test
  name: Pin Test
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
permissions:
  - request.read.outbound
  - request.write.outbound
  - config.read
hooks:
  - onOutboundRequest
config:
  tag: v1
`
	script := `
defineExtension({
  hooks: {
    onOutboundRequest(ctx) {
      return ctx.rewriteRequest([{ op: 'add', path: '/ext_tag', value: ctx.config.tag }], 'pin_tag')
    }
  }
})
`
	installTempExtension(t, extDir, mgr, "pin-test", "1.0.0", manifest, script, []extension.Permission{
		extension.PermRequestReadOutbound,
		extension.PermRequestWriteOutbound,
		extension.PermConfigRead,
	}, true)
	if _, err := mgr.CreateBinding(context.Background(), &model.ExtensionBinding{
		ExtensionID: "pin-test",
		ScopeType:   "channel",
		ScopeID:     strconvItoa(fixture.channel.ID),
		Enabled:     true,
		Mode:        "enforce",
	}); err != nil {
		t.Fatal(err)
	}

	// 捕获请求初始化时的快照，并在热重载后再推进该请求至候选准备与转发阶段。
	path, body := fixture.nonStreamRequest(t, llm.APIFormatOpenAIChatCompletion)
	gin.SetMode(gin.TestMode)
	rec1 := httptest.NewRecorder()
	c1, _ := gin.CreateTestContext(rec1)
	r1 := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	r1.Header.Set("Content-Type", "application/json")
	c1.Request = r1
	c1.Set("api_key_id", fixture.apiKey.ID)

	run1, err := newRelayRun(c1, llm.APIFormatOpenAIChatCompletion, newInbound(llm.APIFormatOpenAIChatCompletion))
	if err != nil {
		t.Fatalf("newRelayRun 1: %v", err)
	}
	close(inFlightEntered)

	// 在途请求 1 已经固定了旧快照，此时执行热重载将配置更新为 v2。
	<-inFlightEntered
	if _, err := mgr.UpdateConfig(context.Background(), "pin-test", map[string]any{"tag": "v2"}); err != nil {
		t.Fatalf("UpdateConfig failed: %v", err)
	}
	close(releaseInFlight)
	<-releaseInFlight
	run1.run()
	reqNum.Add(1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("in-flight request 1 failed: code=%d body=%s", rec1.Code, rec1.Body.String())
	}
	b1 := <-bodies
	if !strings.Contains(b1, `"ext_tag":"v1"`) {
		t.Fatalf("in-flight request did not use pinned v1 snapshot: %s", b1)
	}

	// 新请求 2 必须使用热重载后的 v2 快照。
	rec2, _ := fixture.request(t, llm.APIFormatOpenAIChatCompletion, path, body)
	if rec2.Code != http.StatusOK {
		t.Fatalf("post-reload request 2 failed: code=%d body=%s", rec2.Code, rec2.Body.String())
	}
	b2 := <-bodies
	if !strings.Contains(b2, `"ext_tag":"v2"`) {
		t.Fatalf("post-reload request did not use new v2 snapshot: %s", b2)
	}
}

func strconvItoa(n int) string {
	return string(appendInt(nil, n))
}

func appendInt(dst []byte, n int) []byte {
	if n == 0 {
		return append(dst, '0')
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return append(dst, buf[i:]...)
}
