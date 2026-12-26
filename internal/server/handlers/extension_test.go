package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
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

	// 验证 /ui/manifest 与 /:id 无路由冲突（无 Auth cookie 应返回 401 而非 404/panic）。
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/extensions/ui/manifest?surface=admin", nil)
	engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without auth cookie, got %d body=%s", rec.Code, rec.Body.String())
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
