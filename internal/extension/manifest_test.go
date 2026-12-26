package extension

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestPkg(t *testing.T, root, id, version, manifest, script string) string {
	t.Helper()
	dir := filepath.Join(root, id, version)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if script != "" {
		if err := os.WriteFile(filepath.Join(dir, "main.js"), []byte(script), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestManifestValidationAndUnsupportedHook(t *testing.T) {
	valid := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: sample-rewriter
  name: Sample Rewriter
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
  timeoutMs: 40
permissions:
  - request.read.outbound
  - request.write.outbound
hooks:
  - onOutboundRequest
priority: 50
`
	m, err := ParseManifestBytes([]byte(valid))
	if err != nil {
		t.Fatalf("expected valid manifest, got error: %v", err)
	}
	if m.EffectivePriority() != 50 || m.EffectiveTimeoutMS() != 40 {
		t.Fatalf("unexpected defaults: priority=%d timeout=%d", m.EffectivePriority(), m.EffectiveTimeoutMS())
	}

	nowSupported := strings.Replace(valid, "onOutboundRequest", "onStreamEvent", 1)
	if _, err := ParseManifestBytes([]byte(nowSupported)); err != nil {
		t.Fatalf("expected onStreamEvent to be supported in Batch E, got: %v", err)
	}

	unknown := strings.Replace(valid, "onOutboundRequest", "unknownHookName", 1)
	if _, err := ParseManifestBytes([]byte(unknown)); err == nil || !strings.Contains(err.Error(), "unknown hook") {
		t.Fatalf("expected unknown hook error, got: %v", err)
	}

	traversal := strings.Replace(valid, "main.js", "../escape.js", 1)
	if _, err := ParseManifestBytes([]byte(traversal)); err == nil {
		t.Fatal("expected traversal entrypoint to be rejected")
	}

	tooHighTimeout := strings.Replace(valid, "timeoutMs: 40", "timeoutMs: 9999", 1)
	if _, err := ParseManifestBytes([]byte(tooHighTimeout)); err == nil {
		t.Fatal("expected timeout exceeding host limit to be rejected")
	}
}

func TestScanPackageWithoutExecutingCodeAndDigestChanges(t *testing.T) {
	root := t.TempDir()
	manifest := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: scan-safe
  name: Scan Safe
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
permissions:
  - config.read
hooks:
  - beforeDispatch
`
	// 如果扫描阶段错误地执行了入口脚本，将会抛出异常；扫描只应读取摘要和元数据。
	script := `throw new Error("must not execute during scan");`
	dir := writeTestPkg(t, root, "scan-safe", "1.0.0", manifest, script)

	pkg1, err := ScanPackageDir(root, "scan-safe", "1.0.0")
	if err != nil {
		t.Fatalf("scan failed: %v", err)
	}
	if pkg1.ContentDigest == "" || !pkg1.HasServerCode {
		t.Fatalf("unexpected scan result: %+v", pkg1)
	}

	if err := os.WriteFile(filepath.Join(dir, "main.js"), []byte(script+" // modified"), 0o644); err != nil {
		t.Fatal(err)
	}
	pkg2, err := ScanPackageDir(root, "scan-safe", "1.0.0")
	if err != nil {
		t.Fatalf("re-scan failed: %v", err)
	}
	if pkg1.ContentDigest == pkg2.ContentDigest {
		t.Fatal("expected digest to change after modifying package file")
	}

	// 目录与清单 ID 不一致时应拒绝。
	writeTestPkg(t, root, "wrong-dir", "1.0.0", manifest, "defineExtension({})")
	if _, err := ScanPackageDir(root, "wrong-dir", "1.0.0"); err == nil {
		t.Fatal("expected id mismatch error")
	}

	// 拒绝路径逃逸。
	if _, err := ScanPackageDir(root, "../scan-safe", "1.0.0"); err == nil {
		t.Fatal("expected id traversal rejection")
	}
}

func TestScanRejectsSymlinkWhenSupported(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.js")
	if err := os.WriteFile(outside, []byte("defineExtension({})"), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: sym-ext
  name: Sym Ext
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
hooks:
  - beforeDispatch
`
	dir := writeTestPkg(t, root, "sym-ext", "1.0.0", manifest, "")
	if err := os.Symlink(outside, filepath.Join(dir, "main.js")); err != nil {
		t.Skipf("symlink creation not permitted in this environment: %v", err)
	}
	if _, err := ScanPackageDir(root, "sym-ext", "1.0.0"); err == nil {
		t.Fatal("expected symlink entrypoint to be rejected")
	}
}
