package extension

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bestruirui/octopus/internal/db"
)

func TestUIGrantsDigestIsolationAndAssetSecurity(t *testing.T) {
	if err := db.InitDB("sqlite", filepath.Join(t.TempDir(), "uigrant.db"), false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	root := t.TempDir()
	manifest := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: demo-ui
  name: Demo UI
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
hooks:
  - beforeDispatch
ui:
  client:
    entrypoint: ui/index.js
    apiVersion: 1
    trust: trusted-page
    surfaces: [admin]
    capabilities: [react, shell]
`
	pkgDir := writeTestPkg(t, root, "demo-ui", "1.0.0", manifest, "defineExtension({ hooks: { beforeDispatch(ctx) { return ctx.pass() } } })")
	if err := os.MkdirAll(filepath.Join(pkgDir, "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "ui", "index.js"), []byte("export function setup() {}"), 0o644); err != nil {
		t.Fatal(err)
	}

	mgr, err := NewManager(context.Background(), Options{Dir: root, DB: db.GetDB()})
	if err != nil {
		t.Fatal(err)
	}

	// 安装后端扩展不会自动授予前端权限。
	if _, err := mgr.Install(context.Background(), InstallInput{
		ID:      "demo-ui",
		Version: "1.0.0",
		Enable:  true,
	}); err != nil {
		t.Fatal(err)
	}
	m0, err := mgr.BuildUIManifest(context.Background(), UISurfaceAdmin)
	if err != nil || len(m0.Extensions) != 0 {
		t.Fatalf("backend install must not auto-grant UI: err=%v items=%d", err, len(m0.Extensions))
	}

	pkg, err := ScanPackageDir(root, "demo-ui", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	// 非声明界面（apikey）拒绝授予 trusted-page。
	if _, err := mgr.ApproveUIGrant(context.Background(), ApproveUIGrantInput{
		ExtensionID: "demo-ui",
		Version:     "1.0.0",
		Surface:     UISurfaceAPIKey,
		TrustMode:   UITrustTrustedPage,
		Enabled:     true,
	}); err == nil {
		t.Fatal("expected unsupported surface to be rejected")
	}

	grant, err := mgr.ApproveUIGrant(context.Background(), ApproveUIGrantInput{
		ExtensionID:         "demo-ui",
		Version:             "1.0.0",
		Surface:             UISurfaceAdmin,
		ExpectedAssetDigest: pkg.UIAssetDigest,
		TrustMode:           UITrustTrustedPage,
		Enabled:             true,
		ApprovedBy:          "tester",
	})
	if err != nil {
		t.Fatalf("ApproveUIGrant failed: %v", err)
	}

	m1, err := mgr.BuildUIManifest(context.Background(), UISurfaceAdmin)
	if err != nil || len(m1.Extensions) != 1 || !strings.Contains(m1.Extensions[0].ClientEntryURL, grant.AssetDigest) {
		t.Fatalf("unexpected admin UI manifest: err=%v manifest=%+v", err, m1)
	}

	// 读取合法 UI 资源成功；禁止越界读取服务端 main.js。
	data, ctype, err := mgr.ReadApprovedUIAsset(context.Background(), "demo-ui", grant.AssetDigest, "ui/index.js")
	if err != nil || !strings.Contains(ctype, "javascript") || !strings.Contains(string(data), "setup") {
		t.Fatalf("read ui/index.js failed: err=%v ctype=%q data=%q", err, ctype, string(data))
	}
	if _, _, err := mgr.ReadApprovedUIAsset(context.Background(), "demo-ui", grant.AssetDigest, "main.js"); err == nil {
		t.Fatal("server main.js must not be served via UI assets endpoint")
	}
	if _, _, err := mgr.ReadApprovedUIAsset(context.Background(), "demo-ui", grant.AssetDigest, "ui/../main.js"); err == nil {
		t.Fatal("path traversal must be rejected")
	}

	// 修改 ui/index.js 后旧授权摘要自动失效。
	if err := os.WriteFile(filepath.Join(pkgDir, "ui", "index.js"), []byte("export function setup() { /* tampered */ }"), 0o644); err != nil {
		t.Fatal(err)
	}
	m2, err := mgr.BuildUIManifest(context.Background(), UISurfaceAdmin)
	if err != nil || len(m2.Extensions) != 0 {
		t.Fatalf("tampered UI asset must invalidate old grant: err=%v items=%d", err, len(m2.Extensions))
	}

	// --disable-ui-extensions 应禁用 UI 清单，同时保持后端快照启用。
	mgrDisabledUI, err := NewManager(context.Background(), Options{Dir: root, DB: db.GetDB(), DisableUIExtensions: true})
	if err != nil {
		t.Fatal(err)
	}
	mDisabled, err := mgrDisabledUI.BuildUIManifest(context.Background(), UISurfaceAdmin)
	if err != nil || !mDisabled.Disabled || len(mDisabled.Extensions) != 0 {
		t.Fatalf("disabled UI flag failed: err=%v manifest=%+v", err, mDisabled)
	}
}
