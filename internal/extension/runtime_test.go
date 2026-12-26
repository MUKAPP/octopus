package extension

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bestruirui/octopus/internal/db"
	"github.com/bestruirui/octopus/internal/model"
)

func TestRuntimeCompileExecuteAndFieldRewrite(t *testing.T) {
	manifest := &Manifest{
		APIVersion: SupportedAPIVersion,
		Kind:       SupportedKind,
		Metadata:   ManifestMetadata{ID: "compat-rewriter", Name: "Compat Rewriter", Version: "1.0.0"},
		Runtime:    ManifestRuntime{Type: "javascript", Entrypoint: "main.js", TimeoutMS: 100},
		Permissions: []Permission{
			PermRequestReadOutbound,
			PermRequestWriteOutbound,
		},
		Hooks: []Hook{HookOnOutboundRequest},
	}
	src := `
defineExtension({
  hooks: {
    onOutboundRequest(ctx) {
      const body = ctx.outbound && ctx.outbound.body
      if (!body || Array.isArray(body) || typeof body !== 'object') return ctx.pass()
      const patch = []
      if (Object.prototype.hasOwnProperty.call(body, 'unsupported_option')) {
        patch.push({ op: 'remove', path: '/unsupported_option' })
      }
      patch.push({ op: 'add', path: '/parallel_tool_calls', value: false })
      return ctx.rewriteRequest(patch, 'channel_compat')
    },
  },
})
`
	compiled, err := CompileJavaScript(manifest, src, "digest-1")
	if err != nil {
		t.Fatalf("compile failed: %v", err)
	}

	granted := NewPermissionSet(manifest.Permissions)
	headers := http.Header{}
	headers.Set("Authorization", "Bearer top-secret")
	headers.Set("X-Safe", "ok")
	in := &HookContextInput{
		RequestID:        "101",
		ClientProtocol:   "openai/chat_completions",
		RequestModel:     "gpt-4o",
		OutboundProtocol: "openai/chat_completions",
		OutboundHeaders:  headers,
		OutboundBody:     []byte(`{"model":"gpt-4o","unsupported_option":123}`),
		OutboundIsJSON:   true,
	}
	projected := ProjectContext(in, granted, map[string]any{"x": 1})
	if outMap, ok := projected["outbound"].(map[string]any); ok {
		if _, leaked := outMap["headers"]; leaked {
			t.Fatal("headers projected without request.read.headers permission")
		}
	}

	dec, _, err := ExecuteHook(context.Background(), compiled, HookOnOutboundRequest, projected, granted, HostCallbacks{})
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	if dec.Action != ActionRewriteRequest || dec.Reason != "channel_compat" || len(dec.Patch) != 2 {
		t.Fatalf("unexpected decision: %+v", dec)
	}

	patched, _, err := ApplyJSONPatch(in.OutboundBody, dec.Patch, PatchOptions{ProtectedPaths: []string{"/model", "/stream"}})
	if err != nil {
		t.Fatalf("apply patch failed: %v", err)
	}
	if strings.Contains(string(patched), "unsupported_option") || !strings.Contains(string(patched), `"parallel_tool_calls":false`) {
		t.Fatalf("unexpected patched body: %s", string(patched))
	}

	// 验证未授权动作被拦截。
	_, _, err = ExecuteHook(context.Background(), compiled, HookOnOutboundRequest, projected, NewPermissionSet([]Permission{PermRequestReadOutbound}), HostCallbacks{})
	if err == nil {
		t.Fatal("expected missing write permission error")
	}
}

func TestRuntimeTimeoutInterruptStackCapAndIsolation(t *testing.T) {
	manifest := &Manifest{
		APIVersion:  SupportedAPIVersion,
		Kind:        SupportedKind,
		Metadata:    ManifestMetadata{ID: "loop-ext", Name: "Loop Ext", Version: "1.0.0"},
		Runtime:     ManifestRuntime{Type: "javascript", Entrypoint: "main.js", TimeoutMS: 40},
		Permissions: []Permission{PermRouteFilter},
		Hooks:       []Hook{HookBeforeDispatch},
	}

	loopCompiled, err := CompileJavaScript(manifest, `
defineExtension({
  hooks: {
    beforeDispatch() { while (true) {} }
  }
})`, "d-loop")
	if err != nil {
		t.Fatalf("compile loop failed: %v", err)
	}
	start := time.Now()
	_, _, err = ExecuteHook(context.Background(), loopCompiled, HookBeforeDispatch, map[string]any{}, NewPermissionSet(manifest.Permissions), HostCallbacks{})
	if !errors.Is(err, errExecTimeout) {
		t.Fatalf("expected timeout interrupt error, got: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("interrupt took too long: %v", elapsed)
	}

	stackCompiled, err := CompileJavaScript(manifest, `
defineExtension({
  hooks: {
    beforeDispatch() {
      function recurse() { return recurse() + 1 }
      return recurse()
    }
  }
})`, "d-stack")
	if err != nil {
		t.Fatalf("compile stack failed: %v", err)
	}
	if _, _, err := ExecuteHook(context.Background(), stackCompiled, HookBeforeDispatch, map[string]any{}, NewPermissionSet(manifest.Permissions), HostCallbacks{}); err == nil {
		t.Fatal("expected stack overflow error")
	}

	isoCompiled, err := CompileJavaScript(manifest, `
var count = 0
defineExtension({
  hooks: {
    beforeDispatch(ctx) {
      count++
      return { action: 'pass', audit: { count: count } }
    }
  }
})`, "d-iso")
	if err != nil {
		t.Fatalf("compile isolation script failed: %v", err)
	}
	for i := range 2 {
		dec, _, err := ExecuteHook(context.Background(), isoCompiled, HookBeforeDispatch, map[string]any{}, NewPermissionSet(manifest.Permissions), HostCallbacks{})
		if err != nil {
			t.Fatalf("run %d failed: %v", i, err)
		}
		if dec.Audit["count"] != float64(1) && dec.Audit["count"] != int(1) && dec.Audit["count"] != int64(1) {
			t.Fatalf("VM state leaked across calls: run %d got count=%#v", i, dec.Audit["count"])
		}
	}
}

func TestRuntimeKVAndPermissionGatedHeader(t *testing.T) {
	if err := db.InitDB("sqlite", filepath.Join(t.TempDir(), "kv.db"), false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	store := NewStateStore(db.GetDB())
	ctx := context.Background()

	ver, err := store.KVPut(ctx, "ext-a", "default", "counter", map[string]any{"n": 1}, 60)
	if err != nil || ver != 1 {
		t.Fatalf("KVPut failed: ver=%d err=%v", ver, err)
	}
	if _, _, ok, err := store.KVGet(ctx, "ext-b", "default", "counter"); err != nil || ok {
		t.Fatalf("KV isolation violated: ok=%v err=%v", ok, err)
	}
	swapped, cur, err := store.KVCompareAndSwap(ctx, "ext-a", "default", "counter", 99, map[string]any{"n": 2}, 60)
	if err != nil || swapped || cur != 1 {
		t.Fatalf("CAS should fail on wrong version: swapped=%v cur=%d err=%v", swapped, cur, err)
	}
	swapped, cur, err = store.KVCompareAndSwap(ctx, "ext-a", "default", "counter", 1, map[string]any{"n": 2}, 60)
	if err != nil || !swapped || cur != 2 {
		t.Fatalf("CAS should succeed on matching version: swapped=%v cur=%d err=%v", swapped, cur, err)
	}

	headers := http.Header{}
	headers.Set("Authorization", "Bearer nope")
	headers.Set("X-Octopus-Session-ID", "sess-123")
	if _, ok := GetSafeHeader(headers, "Authorization"); ok {
		t.Fatal("Authorization header must never be readable")
	}
	if v, ok := GetSafeHeader(headers, "X-Octopus-Session-ID"); !ok || v != "sess-123" {
		t.Fatalf("safe header read failed: v=%q ok=%v", v, ok)
	}

	_ = model.ExtensionKV{}
}
