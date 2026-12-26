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
	"testing"

	"github.com/bestruirui/octopus/internal/db"
	"github.com/bestruirui/octopus/internal/extension"
	"github.com/bestruirui/octopus/internal/server/router"
	"github.com/gin-gonic/gin"
)

func TestExtensionRoutesRegisterCleanlyAndServeManifest(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	if err := router.RegisterAll(engine); err != nil {
		t.Fatalf("RegisterAll failed: %v", err)
	}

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
