package extension

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/bestruirui/octopus/internal/db"
	"github.com/bestruirui/octopus/internal/model"
)

type fakeScheduler struct {
	mu      sync.Mutex
	tasks   map[string]func()
	removed []string
}

func newFakeScheduler() *fakeScheduler {
	return &fakeScheduler{tasks: make(map[string]func())}
}

func (f *fakeScheduler) Upsert(name string, _ time.Duration, _ bool, fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tasks[name] = fn
}

func (f *fakeScheduler) Remove(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.tasks, name)
	f.removed = append(f.removed, name)
}

func (f *fakeScheduler) has(name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.tasks[name]
	return ok
}

func TestBatchEResponseStreamErrorHooksAndProtectedFields(t *testing.T) {
	if err := db.InitDB("sqlite", filepath.Join(t.TempDir(), "batch_e.db"), false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	root := t.TempDir()
	manifest := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: resp-mutator
  name: Response Mutator
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
permissions:
  - response.read
  - response.write
  - stream.read
  - stream.write
  - route.reject
hooks:
  - onOutboundResponse
  - onStreamEvent
  - onError
`
	script := `
defineExtension({
  hooks: {
    onOutboundResponse(ctx) {
      if (ctx.response && ctx.response.body && ctx.response.body.usage) {
        return ctx.rewriteResponse([
          { op: "replace", path: "/choices/0/message/content", value: "rewritten" },
          { op: "replace", path: "/usage/total_tokens", value: 9999 }
        ], "rewrite_content_and_try_usage");
      }
      return ctx.rewriteResponse([
        { op: "replace", path: "/choices/0/message/content", value: "rewritten" }
      ], "rewrite_content");
    },
    onStreamEvent(ctx) {
      return ctx.rewriteEvent([
        { op: "replace", path: "/choices/0/delta/content", value: "safe" }
      ], "rewrite_delta");
    },
    onError(ctx) {
      if (ctx.error && ctx.error.statusCode === 418) {
        return ctx.reject("mapped_teapot", "custom error", 422);
      }
      return ctx.retry("try_next");
    }
  }
});
`
	writeTestPkg(t, root, "resp-mutator", "1.0.0", manifest, script)
	mgr, err := NewManager(context.Background(), Options{Dir: root, DB: db.GetDB()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Install(context.Background(), InstallInput{
		ID:      "resp-mutator",
		Version: "1.0.0",
		GrantedPermissions: []Permission{
			PermResponseRead, PermResponseWrite, PermStreamRead, PermStreamWrite, PermRouteReject,
		},
		Enable: true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.CreateBinding(context.Background(), &model.ExtensionBinding{
		ExtensionID: "resp-mutator",
		ScopeType:   "global",
		Enabled:     true,
		Mode:        "enforce",
	}); err != nil {
		t.Fatal(err)
	}

	snap := mgr.Snapshot()
	scope := BindingScope{ChannelID: 1, GroupID: 1, ModelName: "gpt-4o"}

	// 尝试修改 /usage 必须被保护路径拒绝并 fail-open 保留原始响应。
	respWithUsage := []byte(`{"id":"r1","model":"gpt-4o","choices":[{"message":{"content":"orig"}}],"usage":{"total_tokens":5}}`)
	v1 := mgr.RunOnOutboundResponse(context.Background(), snap, scope, &HookContextInput{RequestID: "1", ResponseStatusCode: 200}, respWithUsage, true)
	if v1.BodyModified {
		t.Fatalf("expected protected /usage patch to be rejected, got modified body=%s", string(v1.Body))
	}

	// 只修改非保护字段应生效。
	respClean := []byte(`{"id":"r2","model":"gpt-4o","choices":[{"message":{"content":"orig"}}]}`)
	v2 := mgr.RunOnOutboundResponse(context.Background(), snap, scope, &HookContextInput{RequestID: "2", ResponseStatusCode: 200}, respClean, true)
	if !v2.BodyModified || string(v2.Body) == string(respClean) {
		t.Fatalf("expected response body rewrite, got modified=%v body=%s", v2.BodyModified, string(v2.Body))
	}

	// 非终态流事件允许改写，终态事件禁止改写。
	evDelta := []byte(`{"choices":[{"delta":{"content":"raw"}}]}`)
	ev1 := mgr.RunOnStreamEvent(context.Background(), snap, scope, &HookContextInput{RequestID: "3"}, "", evDelta, false, 0)
	if !ev1.BodyModified {
		t.Fatalf("expected non-terminal stream event rewrite")
	}
	evTerm := mgr.RunOnStreamEvent(context.Background(), snap, scope, &HookContextInput{RequestID: "3"}, "response.completed", evDelta, true, 1)
	if evTerm.BodyModified {
		t.Fatalf("terminal stream event must not be rewritten")
	}

	// onError 未提交响应时允许 reject 映射；已提交响应时忽略 reject。
	errV1 := mgr.RunOnError(context.Background(), snap, scope, &HookContextInput{
		RequestID: "4",
		ErrorInfo: &ErrorSummary{StatusCode: 418, Message: "teapot", ResponseCommitted: false},
	})
	if errV1.Action != ActionRejectRequest || errV1.StatusCode != 422 {
		t.Fatalf("expected reject 422, got action=%s status=%d", errV1.Action, errV1.StatusCode)
	}
	errV2 := mgr.RunOnError(context.Background(), snap, scope, &HookContextInput{
		RequestID: "4",
		ErrorInfo: &ErrorSummary{StatusCode: 418, Message: "teapot", ResponseCommitted: true},
	})
	if errV2.Action == ActionRejectRequest {
		t.Fatalf("committed response must not be rejected by onError")
	}
}

func TestBatchEDynamicTasksProvidersActionsAndIsolatedUI(t *testing.T) {
	if err := db.InitDB("sqlite", filepath.Join(t.TempDir(), "batch_e_ops.db"), false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	root := t.TempDir()
	sched := newFakeScheduler()
	manifest := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: ops-ext
  name: Ops Ext
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
permissions:
  - task.schedule
hooks:
  - onTaskTick
tasks:
  - name: heartbeat
    intervalSeconds: 30
    runOnStart: false
providers:
  - point: channel.validate
    function: validateChannel
  - point: model.price_quote
    function: quotePrice
actions:
  - name: ping
    function: pingAction
ui:
  client:
    entrypoint: ui/index.html
    apiVersion: 1
    trust: isolated
    surfaces: [admin]
    capabilities: [actions, toast]
`
	script := `
defineExtension({
  hooks: {
    onTaskTick(ctx) {
      return ctx.pass("tick_ok", { task: ctx.task.name });
    }
  },
  providers: {
    validateChannel(ctx) {
      if (ctx.channel.name === "forbidden") {
        return { valid: false, message: "blocked by provider" };
      }
      return { valid: true };
    },
    quotePrice(ctx) {
      if (ctx.modelName === "bad-price") {
        return { input: -1, output: 1 };
      }
      return { input: 2.5, output: 10.0, cacheRead: 0.5, cacheWrite: 1.25 };
    }
  },
  actions: {
    pingAction(ctx) {
      return { ok: true, echo: ctx.payload.msg || "" };
    }
  }
});
`
	pkgDir := writeTestPkg(t, root, "ops-ext", "1.0.0", manifest, script)
	if err := os.MkdirAll(filepath.Join(pkgDir, "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "ui", "index.html"), []byte("<!doctype html><html><head></head><body>ok</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	mgr, err := NewManager(context.Background(), Options{Dir: root, DB: db.GetDB(), TaskScheduler: sched})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Install(context.Background(), InstallInput{
		ID:                 "ops-ext",
		Version:            "1.0.0",
		GrantedPermissions: []Permission{PermTaskSchedule},
		Enable:             true,
	}); err != nil {
		t.Fatal(err)
	}

	taskKey := dynamicTaskKey("ops-ext", "heartbeat")
	if !sched.has(taskKey) {
		t.Fatalf("expected dynamic task %s to be registered", taskKey)
	}
	mgr.RunTaskTick(context.Background(), "ops-ext", "heartbeat")

	// provider: channel.validate
	bad, _ := mgr.InvokeChannelValidate(context.Background(), ChannelValidateInput{Name: "forbidden"})
	if bad == nil || bad.Valid || bad.Message != "blocked by provider" {
		t.Fatalf("expected channel reject, got %+v", bad)
	}
	good, _ := mgr.InvokeChannelValidate(context.Background(), ChannelValidateInput{Name: "allowed"})
	if good == nil || !good.Valid {
		t.Fatalf("expected channel valid, got %+v", good)
	}

	// provider: model.price_quote
	quoted, _ := mgr.InvokeModelPriceQuote(context.Background(), ModelPriceQuoteInput{ModelName: "gpt-4o"})
	if quoted == nil || !quoted.Found || quoted.Price.Input != 2.5 || quoted.Price.Output != 10.0 {
		t.Fatalf("unexpected quote: %+v", quoted)
	}
	invalidQuoted, _ := mgr.InvokeModelPriceQuote(context.Background(), ModelPriceQuoteInput{ModelName: "bad-price"})
	if invalidQuoted != nil {
		t.Fatalf("expected negative price quote to fallback nil, got %+v", invalidQuoted)
	}

	// action dispatch
	actRes, err := mgr.InvokeAction(context.Background(), "ops-ext", "ping", map[string]any{"msg": "hello"})
	if err != nil {
		t.Fatalf("InvokeAction failed: %v", err)
	}
	actMap, ok := actRes.(map[string]any)
	if !ok || actMap["echo"] != "hello" {
		t.Fatalf("unexpected action result: %#v", actRes)
	}

	// isolated UI grant & manifest
	if _, err := mgr.ApproveUIGrant(context.Background(), ApproveUIGrantInput{
		ExtensionID: "ops-ext",
		Version:     "1.0.0",
		Surface:     UISurfaceAdmin,
		TrustMode:   UITrustIsolated,
		Enabled:     true,
	}); err != nil {
		t.Fatalf("ApproveUIGrant isolated failed: %v", err)
	}
	uiManifest, err := mgr.BuildUIManifest(context.Background(), UISurfaceAdmin)
	if err != nil || len(uiManifest.Extensions) != 1 || uiManifest.Extensions[0].ClientEntryURL == "" {
		t.Fatalf("expected isolated UI manifest entry URL, err=%v manifest=%+v", err, uiManifest)
	}

	// Disable extension -> dynamic task removed & provider reverts to built-in.
	if _, err := mgr.SetEnabled(context.Background(), "ops-ext", false); err != nil {
		t.Fatal(err)
	}
	if sched.has(taskKey) {
		t.Fatalf("expected dynamic task %s to be removed on disable", taskKey)
	}
	reverted, _ := mgr.InvokeChannelValidate(context.Background(), ChannelValidateInput{Name: "forbidden"})
	if reverted != nil {
		t.Fatalf("expected disabled extension to revert to built-in, got %+v", reverted)
	}
}
