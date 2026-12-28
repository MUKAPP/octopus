package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/bestruirui/octopus/internal/db"
	"github.com/bestruirui/octopus/internal/extension"
	"github.com/bestruirui/octopus/internal/op"
	"github.com/bestruirui/octopus/internal/server/auth"
	"github.com/bestruirui/octopus/internal/server/router"
	"github.com/gin-gonic/gin"
)

var (
	testRouterOnce   sync.Once
	testRouterEngine *gin.Engine
)

func sharedTestRouterEngine(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	testRouterOnce.Do(func() {
		engine := gin.New()
		if err := router.RegisterAll(engine); err != nil {
			panic(err)
		}
		testRouterEngine = engine
	})
	return testRouterEngine
}

func TestExtensionRoutesRegisterCleanlyAndServeManifest(t *testing.T) {
	engine := sharedTestRouterEngine(t)

	if err := db.InitDB("sqlite", filepath.Join(t.TempDir(), "ext_handler.db"), false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	mgr, err := extension.NewManager(context.Background(), extension.Options{
		Dir: t.TempDir(),
		DB:  db.GetDB(),
	})
	if err != nil {
		t.Fatal(err)
	}
	extension.SetDefaultManager(mgr)
	t.Cleanup(func() { extension.SetDefaultManager(nil) })

	// 验证 /ui/manifest 与 /providers 与 /:id 无路由冲突（无 Auth cookie 应返回 401 而非 404/panic）。
	for _, path := range []string{
		"/api/v1/extensions/ui/manifest?surface=admin",
		"/api/v1/extensions/providers",
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		engine.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 without auth cookie on %s, got %d body=%s", path, rec.Code, rec.Body.String())
		}
	}

	// 直接调用 handler 验证响应结构与 no-store 头。
	rec2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(rec2)
	c2.Request = httptest.NewRequest(http.MethodGet, "/api/v1/extensions/ui/manifest?surface=admin", nil)
	getExtensionUIManifest(c2)
	if rec2.Code != http.StatusOK || rec2.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected manifest response: code=%d cache=%q body=%s", rec2.Code, rec2.Header().Get("Cache-Control"), rec2.Body.String())
	}
}

func TestExtensionProvidersActionAndIsolatedAssetCSP(t *testing.T) {
	gin.SetMode(gin.TestMode)

	if err := db.InitDB("sqlite", filepath.Join(t.TempDir(), "ext_batch_e.db"), false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	root := t.TempDir()
	pkgDir := filepath.Join(root, "iso-ext", "1.0.0")
	if err := os.MkdirAll(filepath.Join(pkgDir, "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: iso-ext
  name: Iso Ext
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
actions:
  - name: hello
    function: sayHello
ui:
  client:
    entrypoint: ui/index.html
    apiVersion: 1
    trust: isolated
    surfaces: [admin]
    capabilities: [actions]
`
	if err := os.WriteFile(filepath.Join(pkgDir, "manifest.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "main.js"), []byte(`defineExtension({ actions: { sayHello(ctx) { return { greeting: "hi " + (ctx.payload.name || "") }; } } });`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "ui", "index.html"), []byte("<!doctype html><html><head></head><body>hi</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	mgr, err := extension.NewManager(context.Background(), extension.Options{Dir: root, DB: db.GetDB()})
	if err != nil {
		t.Fatal(err)
	}
	extension.SetDefaultManager(mgr)
	t.Cleanup(func() { extension.SetDefaultManager(nil) })

	if _, err := mgr.Install(context.Background(), extension.InstallInput{ID: "iso-ext", Version: "1.0.0", Enable: true}); err != nil {
		t.Fatal(err)
	}
	grant, err := mgr.ApproveUIGrant(context.Background(), extension.ApproveUIGrantInput{
		ExtensionID: "iso-ext",
		Version:     "1.0.0",
		Surface:     extension.UISurfaceAdmin,
		TrustMode:   extension.UITrustIsolated,
		Enabled:     true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 调用 listExtensionProviders。
	recProv := httptest.NewRecorder()
	cProv, _ := gin.CreateTestContext(recProv)
	cProv.Request = httptest.NewRequest(http.MethodGet, "/api/v1/extensions/providers", nil)
	listExtensionProviders(cProv)
	if recProv.Code != http.StatusOK || !strings.Contains(recProv.Body.String(), "channel.validate") {
		t.Fatalf("unexpected providers response: code=%d body=%s", recProv.Code, recProv.Body.String())
	}

	// 调用 invokeExtensionAction。
	body, _ := json.Marshal(map[string]any{"name": "world"})
	recAct := httptest.NewRecorder()
	cAct, _ := gin.CreateTestContext(recAct)
	cAct.Params = gin.Params{{Key: "id", Value: "iso-ext"}, {Key: "action", Value: "hello"}}
	cAct.Request = httptest.NewRequest(http.MethodPost, "/api/v1/extensions/iso-ext/actions/hello", bytes.NewReader(body))
	cAct.Request.Header.Set("Content-Type", "application/json")
	invokeExtensionAction(cAct)
	if recAct.Code != http.StatusOK || !strings.Contains(recAct.Body.String(), "hi world") {
		t.Fatalf("unexpected action response: code=%d body=%s", recAct.Code, recAct.Body.String())
	}

	// 验证 HTML 扩展资源返回严格 CSP 与 nosniff。
	recAsset := httptest.NewRecorder()
	cAsset, _ := gin.CreateTestContext(recAsset)
	cAsset.Params = gin.Params{
		{Key: "id", Value: "iso-ext"},
		{Key: "digest", Value: grant.AssetDigest},
		{Key: "filepath", Value: "/ui/index.html"},
	}
	cAsset.Request = httptest.NewRequest(http.MethodGet, "/api/v1/extensions/ui/assets/iso-ext/"+grant.AssetDigest+"/ui/index.html", nil)
	getExtensionUIAsset(cAsset)
	if recAsset.Code != http.StatusOK {
		t.Fatalf("unexpected asset status: %d body=%s", recAsset.Code, recAsset.Body.String())
	}
	if csp := recAsset.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") {
		t.Fatalf("expected strict CSP on html asset, got %q", csp)
	}
	if recAsset.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("expected nosniff header")
	}
}

func setupAuthenticatedExtensionEngine(t *testing.T, extDir string) (*gin.Engine, *extension.Manager, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	if err := db.InitDB("sqlite", filepath.Join(t.TempDir(), "ext_phase_b.db"), false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := op.InitCache(); err != nil {
		t.Fatal(err)
	}
	if err := op.UserInit(); err != nil {
		t.Fatal(err)
	}
	mgr, err := extension.NewManager(context.Background(), extension.Options{
		Dir: extDir,
		DB:  db.GetDB(),
	})
	if err != nil {
		t.Fatal(err)
	}
	extension.SetDefaultManager(mgr)
	t.Cleanup(func() {
		mgr.Shutdown()
		extension.SetDefaultManager(nil)
	})

	token, _, err := auth.GenerateJWTToken(300)
	if err != nil {
		t.Fatal(err)
	}
	return sharedTestRouterEngine(t), mgr, token
}

func doAuthExtReq(engine *gin.Engine, token, method, target, host string, body []byte, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, bytes.NewReader(body))
	if host != "" {
		req.Host = host
	}
	req.AddCookie(&http.Cookie{Name: "auth", Value: token})
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	return rec
}

func TestExtensionSameOriginAndRequireJSON(t *testing.T) {
	engine, _, token := setupAuthenticatedExtensionEngine(t, t.TempDir())

	// GET allowed even with cross-site headers.
	recGet := doAuthExtReq(engine, token, http.MethodGet, "/api/v1/extensions", "localhost:8080", nil, map[string]string{
		"Origin":         "http://evil.com",
		"Sec-Fetch-Site": "cross-site",
	})
	if recGet.Code != http.StatusOK {
		t.Fatalf("expected GET 200, got %d body=%s", recGet.Code, recGet.Body.String())
	}

	// SameOrigin rejections on write routes (including X-Forwarded-Host spoof).
	badOriginCases := []struct {
		name    string
		headers map[string]string
	}{
		{
			name:    "origin-null",
			headers: map[string]string{"Origin": "null", "Content-Type": "application/json"},
		},
		{
			name:    "sec-fetch-cross-site",
			headers: map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "http://localhost:8080", "Content-Type": "application/json"},
		},
		{
			name:    "sec-fetch-same-site-no-origin-referer",
			headers: map[string]string{"Sec-Fetch-Site": "same-site", "Content-Type": "application/json"},
		},
		{
			name:    "port-mismatch",
			headers: map[string]string{"Origin": "http://localhost:3000", "Content-Type": "application/json"},
		},
		{
			name:    "x-forwarded-host-ignored",
			headers: map[string]string{"Origin": "http://evil.com", "X-Forwarded-Host": "evil.com", "Content-Type": "application/json"},
		},
		{
			name:    "referer-mismatch",
			headers: map[string]string{"Referer": "http://evil.com/page", "Content-Type": "application/json"},
		},
	}
	for _, tc := range badOriginCases {
		rec := doAuthExtReq(engine, token, http.MethodPost, "/api/v1/extensions/scan", "localhost:8080", []byte(`{}`), tc.headers)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s: expected 403, got %d body=%s", tc.name, rec.Code, rec.Body.String())
		}
	}

	// RequireExtensionJSON rejects missing Content-Type on POST /scan and DELETE routes.
	for _, reqCase := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/v1/extensions/scan"},
		{http.MethodDelete, "/api/v1/extensions/some-ext?expected_revision=1"},
		{http.MethodDelete, "/api/v1/extensions/bindings/1?expected_revision=1"},
		{http.MethodDelete, "/api/v1/extensions/policies/some-pol?expected_revision=1"},
	} {
		rec := doAuthExtReq(engine, token, reqCase.method, reqCase.path, "localhost:8080", nil, map[string]string{
			"Origin": "http://localhost:8080",
		})
		if rec.Code != http.StatusUnsupportedMediaType {
			t.Fatalf("%s %s without JSON Content-Type: expected 415, got %d body=%s", reqCase.method, reqCase.path, rec.Code, rec.Body.String())
		}
	}

	// Valid same-origin JSON request succeeds, and empty Origin/Referer/Sec-Fetch-Site CLI request succeeds.
	recOK1 := doAuthExtReq(engine, token, http.MethodPost, "/api/v1/extensions/scan", "localhost:8080", []byte(`{}`), map[string]string{
		"Origin":       "http://localhost:8080",
		"Content-Type": "application/json",
	})
	if recOK1.Code != http.StatusOK {
		t.Fatalf("expected same-origin scan 200, got %d body=%s", recOK1.Code, recOK1.Body.String())
	}
	recOK2 := doAuthExtReq(engine, token, http.MethodPost, "/api/v1/extensions/scan", "localhost:8080", []byte(`{}`), map[string]string{
		"Content-Type": "application/json",
	})
	if recOK2.Code != http.StatusOK {
		t.Fatalf("expected cli scan 200, got %d body=%s", recOK2.Code, recOK2.Body.String())
	}
}

func TestExtensionMetricsAndRoutingPolicyEndpoints(t *testing.T) {
	engine, mgr, token := setupAuthenticatedExtensionEngine(t, t.TempDir())
	mgr.RecordRouteEvaluation(false)
	mgr.RecordRouteEvaluation(true)
	mgr.RecordQuotaDiscrepancy()

	// 1. Metrics endpoint.
	recMetrics := doAuthExtReq(engine, token, http.MethodGet, "/api/v1/extensions/metrics", "localhost:8080", nil, nil)
	if recMetrics.Code != http.StatusOK {
		t.Fatalf("GET /metrics failed: %d body=%s", recMetrics.Code, recMetrics.Body.String())
	}
	var metricsResp struct {
		Data extension.ExtensionMetricsSnapshot `json:"data"`
	}
	if err := json.Unmarshal(recMetrics.Body.Bytes(), &metricsResp); err != nil {
		t.Fatalf("decode metrics: %v", err)
	}
	if metricsResp.Data.Route.Evaluations != 2 || metricsResp.Data.Route.Exhausted != 1 || metricsResp.Data.Quota.UpstreamDiscrepancyCount != 1 {
		t.Fatalf("unexpected metrics snapshot: %+v", metricsResp.Data)
	}

	// 2. RoutingPolicy upsert via policy_yaml, invalid rejection (400), conflict (409), policy_json, export, import, delete.
	policyYAML := `
apiVersion: octopus.extension/v1
kind: RoutingPolicy
metadata:
  id: pol-test-1
  version: 1
  name: Test Policy
  enabled: true
  priority: 50
match:
  model_names: [gpt-test]
session:
  minTurns: 2
  maxTurns: 10
decision:
  before_min: skip_candidate
  at_max: reject_request
  unknown: skip_candidate
`
	bodyYAML, _ := json.Marshal(map[string]any{"policy_yaml": policyYAML})
	recCreate := doAuthExtReq(engine, token, http.MethodPost, "/api/v1/extensions/policies", "localhost:8080", bodyYAML, map[string]string{
		"Origin":       "http://localhost:8080",
		"Content-Type": "application/json",
	})
	if recCreate.Code != http.StatusOK {
		t.Fatalf("POST /policies failed: %d body=%s", recCreate.Code, recCreate.Body.String())
	}

	// Invalid policy (minTurns >= maxTurns) -> 400.
	badBody, _ := json.Marshal(map[string]any{"policy_json": `{"apiVersion":"octopus.extension/v1","kind":"RoutingPolicy","metadata":{"id":"bad-pol","version":1},"session":{"minTurns":10,"maxTurns":5},"decision":{"before_min":"skip_candidate"}}`})
	recBad := doAuthExtReq(engine, token, http.MethodPost, "/api/v1/extensions/policies", "localhost:8080", badBody, map[string]string{
		"Content-Type": "application/json",
	})
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid policy, got %d body=%s", recBad.Code, recBad.Body.String())
	}

	// Revision conflict -> 409.
	conflictBody, _ := json.Marshal(map[string]any{
		"expected_revision": 99,
		"policy_yaml":       policyYAML,
	})
	recConflict := doAuthExtReq(engine, token, http.MethodPost, "/api/v1/extensions/policies", "localhost:8080", conflictBody, map[string]string{
		"Content-Type": "application/json",
	})
	if recConflict.Code != http.StatusConflict {
		t.Fatalf("expected 409 for revision conflict, got %d body=%s", recConflict.Code, recConflict.Body.String())
	}

	// List & Export.
	recList := doAuthExtReq(engine, token, http.MethodGet, "/api/v1/extensions/policies", "localhost:8080", nil, nil)
	if recList.Code != http.StatusOK || !strings.Contains(recList.Body.String(), "pol-test-1") {
		t.Fatalf("GET /policies failed: %d body=%s", recList.Code, recList.Body.String())
	}
	recExport := doAuthExtReq(engine, token, http.MethodGet, "/api/v1/extensions/policies/export", "localhost:8080", nil, nil)
	if recExport.Code != http.StatusOK || !strings.Contains(recExport.Body.String(), "pol-test-1") {
		t.Fatalf("GET /policies/export failed: %d body=%s", recExport.Code, recExport.Body.String())
	}

	// Import bundle containing policy_json string item (frontend format).
	importPayload, _ := json.Marshal(map[string]any{
		"version": 1,
		"policies": []map[string]any{
			{
				"policy_json": `{"apiVersion":"octopus.extension/v1","kind":"RoutingPolicy","metadata":{"id":"pol-imported-json","version":1},"session":{"minTurns":1,"maxTurns":8},"decision":{"before_min":"skip_candidate","at_max":"skip_candidate","unknown":"pass"}}`,
			},
		},
	})
	recImport := doAuthExtReq(engine, token, http.MethodPost, "/api/v1/extensions/policies/import", "localhost:8080", importPayload, map[string]string{
		"Content-Type": "application/json",
	})
	if recImport.Code != http.StatusOK || !strings.Contains(recImport.Body.String(), "pol-imported-json") {
		t.Fatalf("POST /policies/import failed: %d body=%s", recImport.Code, recImport.Body.String())
	}

	// Delete via query expected_revision and via JSON body.
	recDelQuery := doAuthExtReq(engine, token, http.MethodDelete, "/api/v1/extensions/policies/pol-test-1?expected_revision=1", "localhost:8080", []byte(`{}`), map[string]string{
		"Content-Type": "application/json",
	})
	if recDelQuery.Code != http.StatusOK {
		t.Fatalf("DELETE /policies/pol-test-1 failed: %d body=%s", recDelQuery.Code, recDelQuery.Body.String())
	}
	recDelBody := doAuthExtReq(engine, token, http.MethodDelete, "/api/v1/extensions/policies/pol-imported-json", "localhost:8080", []byte(`{"expected_revision":1}`), map[string]string{
		"Content-Type": "application/json",
	})
	if recDelBody.Code != http.StatusOK {
		t.Fatalf("DELETE /policies/pol-imported-json via body failed: %d body=%s", recDelBody.Code, recDelBody.Body.String())
	}
}

func TestChannelFetchModelUsesModelDiscoverProvider(t *testing.T) {
	root := t.TempDir()
	pkgDir := filepath.Join(root, "discover-ext", "1.0.0")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: discover-ext
  name: Discover Ext
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
providers:
  - point: model.discover
    function: discoverModels
`
	script := `
defineExtension({
  providers: {
    discoverModels(ctx) {
      return {
        models: ctx.fetchedModels.concat(["ext-discovered-model"]),
        replace: false
      };
    }
  }
});
`
	if err := os.WriteFile(filepath.Join(pkgDir, "manifest.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "main.js"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}

	engine, mgr, token := setupAuthenticatedExtensionEngine(t, root)
	if _, err := mgr.Install(context.Background(), extension.InstallInput{
		ID:      "discover-ext",
		Version: "1.0.0",
		Enable:  true,
	}); err != nil {
		t.Fatal(err)
	}

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"upstream-model"}]}`))
	}))
	defer upstream.Close()

	body, _ := json.Marshal(map[string]any{
		"name":      "ch-fetch",
		"type":      "openai/chat_completions",
		"base_urls": []map[string]any{{"url": upstream.URL}},
		"keys":      []map[string]any{{"enabled": true, "channel_key": "sk-test"}},
	})
	rec := doAuthExtReq(engine, token, http.MethodPost, "/api/v1/channel/fetch-model", "localhost:8080", body, map[string]string{
		"Content-Type": "application/json",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /channel/fetch-model failed: %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "upstream-model") || !strings.Contains(rec.Body.String(), "ext-discovered-model") {
		t.Fatalf("expected merged discovered models, got %s", rec.Body.String())
	}
}
