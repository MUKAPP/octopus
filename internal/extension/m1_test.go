package extension

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bestruirui/octopus/internal/db"
	"github.com/bestruirui/octopus/internal/extension/conversation"
	"github.com/bestruirui/octopus/internal/model"
	"gorm.io/gorm"
)

func initTestExtensionDB(t *testing.T, name string) {
	t.Helper()
	if err := db.InitDB("sqlite", filepath.Join(t.TempDir(), name), false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
}

func TestR1_1_PermConfigReadEnforcement(t *testing.T) {
	initTestExtensionDB(t, "r1_1.db")
	ctx := context.Background()

	// 1. ProjectContext only projects config when PermConfigRead is granted.
	in := &HookContextInput{RequestID: "1", ClientProtocol: "openai/chat_completions", RequestModel: "gpt-4o"}
	cfg := map[string]any{"secretThreshold": 15}
	withoutPerm := ProjectContext(in, NewPermissionSet([]Permission{PermRouteFilter}), cfg)
	if _, exists := withoutPerm["config"]; exists {
		t.Fatalf("ProjectContext leaked config without PermConfigRead: %+v", withoutPerm)
	}
	withPerm := ProjectContext(in, NewPermissionSet([]Permission{PermConfigRead}), cfg)
	if gotCfg, ok := withPerm["config"].(map[string]any); !ok || gotCfg["secretThreshold"] != float64(15) && gotCfg["secretThreshold"] != 15 {
		t.Fatalf("ProjectContext should project config with PermConfigRead, got %#v", withPerm["config"])
	}

	// 2. Providers & Actions only expose config when PermConfigRead is granted.
	root := t.TempDir()
	manifest := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: cfg-guard
  name: Config Guard
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
permissions:
  - config.read
providers:
  - point: channel.validate
    function: validateChan
  - point: model.price_quote
    function: quoteModel
actions:
  - name: check_cfg
    function: checkCfgAction
config:
  marker: expected-val
`
	script := `
defineExtension({
  providers: {
    validateChan(ctx) {
      return { valid: true, message: ctx.config && ctx.config.marker ? "has_config:" + ctx.config.marker : "no_config" };
    },
    quoteModel(ctx) {
      if (ctx.config && ctx.config.marker) {
        return { input: 2.0, output: 4.0 };
      }
      return { input: 1.0, output: 3.0 };
    }
  },
  actions: {
    checkCfgAction(ctx) {
      return { hasConfig: Boolean(ctx.config && ctx.config.marker) };
    }
  }
});
`
	writeTestPkg(t, root, "cfg-guard", "1.0.0", manifest, script)
	mgr, err := NewManager(ctx, Options{Dir: root, DB: db.GetDB()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mgr.Shutdown)

	// Install WITHOUT PermConfigRead
	ext, err := mgr.Install(ctx, InstallInput{
		ID:                 "cfg-guard",
		Version:            "1.0.0",
		GrantedPermissions: nil,
		Enable:             true,
	})
	if err != nil {
		t.Fatal(err)
	}

	valRes, _ := mgr.InvokeChannelValidate(ctx, ChannelValidateInput{ChannelID: 1, Name: "c1"})
	if valRes == nil || valRes.Message != "no_config" {
		t.Fatalf("expected no_config without PermConfigRead, got %+v", valRes)
	}
	priceRes, _ := mgr.InvokeModelPriceQuote(ctx, ModelPriceQuoteInput{ModelName: "gpt-4o"})
	if priceRes == nil || priceRes.Price.Input != 1.0 {
		t.Fatalf("expected 1.0 price without PermConfigRead, got %+v", priceRes)
	}
	actRes, err := mgr.InvokeAction(ctx, "cfg-guard", "check_cfg", nil)
	if err != nil || actRes.(map[string]any)["hasConfig"] != false {
		t.Fatalf("expected hasConfig=false without PermConfigRead, got %#v err=%v", actRes, err)
	}

	// Grant PermConfigRead and re-verify
	if _, err := mgr.UpdatePermissions(ctx, "cfg-guard", []Permission{PermConfigRead}, ext.Revision); err != nil {
		t.Fatal(err)
	}
	valRes2, _ := mgr.InvokeChannelValidate(ctx, ChannelValidateInput{ChannelID: 1, Name: "c1"})
	if valRes2 == nil || valRes2.Message != "has_config:expected-val" {
		t.Fatalf("expected has_config with PermConfigRead, got %+v", valRes2)
	}
	priceRes2, _ := mgr.InvokeModelPriceQuote(ctx, ModelPriceQuoteInput{ModelName: "gpt-4o"})
	if priceRes2 == nil || priceRes2.Price.Input != 2.0 {
		t.Fatalf("expected 2.0 price with PermConfigRead, got %+v", priceRes2)
	}
	actRes2, err := mgr.InvokeAction(ctx, "cfg-guard", "check_cfg", nil)
	if err != nil || actRes2.(map[string]any)["hasConfig"] != true {
		t.Fatalf("expected hasConfig=true with PermConfigRead, got %#v err=%v", actRes2, err)
	}
}

func TestR1_3_ListAndGetExtensionIncludeUIAssetDigest(t *testing.T) {
	initTestExtensionDB(t, "r1_3.db")
	ctx := context.Background()
	root := t.TempDir()

	manifest := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: ui-digest-ext
  name: UI Digest Ext
  version: 1.0.0
ui:
  client:
    entrypoint: ui/index.js
    apiVersion: 1
    trust: trusted-page
    surfaces: [admin]
    capabilities: [react]
`
	pkgDir := writeTestPkg(t, root, "ui-digest-ext", "1.0.0", manifest, "")
	if err := os.MkdirAll(filepath.Join(pkgDir, "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "ui", "index.js"), []byte("export function setup(){}"), 0o644); err != nil {
		t.Fatal(err)
	}

	pkg, err := ScanPackageDir(root, "ui-digest-ext", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}

	mgr, err := NewManager(ctx, Options{Dir: root, DB: db.GetDB()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mgr.Shutdown)

	if _, err := mgr.Install(ctx, InstallInput{ID: "ui-digest-ext", Version: "1.0.0", Enable: true}); err != nil {
		t.Fatal(err)
	}

	list, err := mgr.ListExtensions(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("ListExtensions failed: err=%v len=%d", err, len(list))
	}
	if got := list[0]["ui_asset_digest"]; got != pkg.UIAssetDigest {
		t.Fatalf("ListExtensions ui_asset_digest = %v, want %s", got, pkg.UIAssetDigest)
	}

	detail, err := mgr.GetExtension(ctx, "ui-digest-ext")
	if err != nil {
		t.Fatal(err)
	}
	if got := detail["ui_asset_digest"]; got != pkg.UIAssetDigest {
		t.Fatalf("GetExtension ui_asset_digest = %v, want %s", got, pkg.UIAssetDigest)
	}
}

func TestR1_5_BindingGenerationLockingAndChannelJointSave(t *testing.T) {
	initTestExtensionDB(t, "r1_5.db")
	ctx := context.Background()
	root := t.TempDir()

	manifest := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: gen-guard
  name: Gen Guard
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
permissions:
  - route.filter
hooks:
  - beforeDispatch
`
	writeTestPkg(t, root, "gen-guard", "1.0.0", manifest, `defineExtension({ hooks: { beforeDispatch(ctx) { return ctx.skip("blocked_by_guard"); } } });`)

	mgr, err := NewManager(ctx, Options{Dir: root, DB: db.GetDB()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mgr.Shutdown)

	ext, err := mgr.Install(ctx, InstallInput{
		ID:                 "gen-guard",
		Version:            "1.0.0",
		GrantedPermissions: []Permission{PermRouteFilter},
		Enable:             true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Create channel and lock generation via SaveChannelBindings.
	ch := model.Channel{ID: 10, Name: "chan-10", Type: "openai"}
	rev := ext.Revision
	err = mgr.SaveChannelBindings(ctx, []model.ChannelExtensionBindingInput{
		{
			Action:           "create",
			ExtensionID:      "gen-guard",
			ExpectedRevision: &rev,
			Enabled:          true,
			Required:         true,
			Mode:             "enforce",
			OnMismatch:       "skip_candidate",
		},
	}, func(tx *gorm.DB) (int, error) {
		if err := tx.Create(&ch).Error; err != nil {
			return 0, err
		}
		return ch.ID, nil
	})
	if err != nil {
		t.Fatalf("SaveChannelBindings create failed: %v", err)
	}

	bindings, err := mgr.ListBindings(ctx, "gen-guard")
	if err != nil || len(bindings) != 1 {
		t.Fatalf("ListBindings failed: err=%v len=%d", err, len(bindings))
	}
	b := bindings[0]
	if b.ScopeGeneration == 0 || b.ScopeGeneration != ch.Generation {
		t.Fatalf("expected locked ScopeGeneration %d, got %d", ch.Generation, b.ScopeGeneration)
	}
	if !b.Valid || b.Status != "active" {
		t.Fatalf("expected active valid binding, got %+v", b)
	}

	// 2. SaveChannelBindings update (without ExpectedRevision > 0!) and CAS conflict check.
	if err := mgr.SaveChannelBindings(ctx, []model.ChannelExtensionBindingInput{
		{
			Action:          "update",
			ID:              b.ID,
			BindingRevision: 999,
			Enabled:         true,
			Mode:            "enforce",
			OnMismatch:      "skip_candidate",
		},
	}, func(tx *gorm.DB) (int, error) { return ch.ID, nil }); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("expected ErrRevisionConflict on stale binding_revision, got %v", err)
	}

	if err := mgr.SaveChannelBindings(ctx, []model.ChannelExtensionBindingInput{
		{
			Action:          "update",
			ID:              b.ID,
			BindingRevision: b.Revision,
			Enabled:         true,
			Required:        true,
			Mode:            "enforce",
			OnMismatch:      "skip_candidate",
		},
	}, func(tx *gorm.DB) (int, error) { return ch.ID, nil }); err != nil {
		t.Fatalf("SaveChannelBindings update failed: %v", err)
	}

	// 3. Delete channel and recreate with same ID -> new Generation -> stale_resource_generation!
	if err := db.GetDB().Delete(&model.Channel{}, ch.ID).Error; err != nil {
		t.Fatal(err)
	}
	recreated := model.Channel{ID: 10, Name: "chan-10-recreated", Type: "openai"}
	if err := db.GetDB().Create(&recreated).Error; err != nil {
		t.Fatal(err)
	}
	if recreated.Generation == ch.Generation {
		t.Fatal("expected recreated channel to get a new Generation")
	}
	if err := mgr.Reload(ctx); err != nil {
		t.Fatal(err)
	}

	annotated, err := mgr.ListBindings(ctx, "gen-guard")
	if err != nil || len(annotated) != 1 {
		t.Fatal(err)
	}
	if annotated[0].Valid || annotated[0].Status != "invalid" || annotated[0].StatusReason != "stale_resource_generation" {
		t.Fatalf("expected stale_resource_generation on required binding, got %+v", annotated[0])
	}
	snap := mgr.Snapshot()
	if !snap.HasRequiredBindingFor(BindingScope{ChannelID: 10}) {
		t.Fatal("required stale binding must keep HasRequiredBindingFor protection")
	}
	v := mgr.RunBeforeDispatch(ctx, snap, BindingScope{ChannelID: 10}, &HookContextInput{RequestID: "99"})
	if v.Action != ActionSkipCandidate || v.Reason != "stale_resource_generation" {
		t.Fatalf("expected required stale binding to block with stale_resource_generation, got %+v", v)
	}

	// Non-required binding with stale generation must be skipped from matching new resource.
	nonReqCh := model.Channel{ID: 20, Name: "chan-20", Type: "openai"}
	if err := db.GetDB().Create(&nonReqCh).Error; err != nil {
		t.Fatal(err)
	}
	nonReqBind, err := mgr.CreateBinding(ctx, &model.ExtensionBinding{
		ExtensionID: "gen-guard",
		ScopeType:   "channel",
		ScopeID:     "20",
		Enabled:     true,
		Required:    false,
		Mode:        "enforce",
	}, ext.Revision)
	if err != nil || nonReqBind.ScopeGeneration != nonReqCh.Generation {
		t.Fatalf("CreateBinding generation lock failed: %+v err=%v", nonReqBind, err)
	}
	_ = db.GetDB().Delete(&model.Channel{}, 20).Error
	_ = db.GetDB().Create(&model.Channel{ID: 20, Name: "chan-20-new", Type: "openai"}).Error
	if err := mgr.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if matched := mgr.Snapshot().MatchBindings(BindingScope{ChannelID: 20}); len(matched) != 0 {
		t.Fatalf("non-required stale binding must not match recreated resource, got %d", len(matched))
	}

	// 4. SaveChannelBindings delete works even after extension is uninstalled (no ExpectedRevision needed).
	if err := mgr.Uninstall(ctx, "gen-guard", ext.Revision); err != nil {
		t.Fatal(err)
	}
	if err := mgr.SaveChannelBindings(ctx, []model.ChannelExtensionBindingInput{
		{
			Action:          "delete",
			ID:              annotated[0].ID,
			BindingRevision: annotated[0].Revision,
		},
	}, func(tx *gorm.DB) (int, error) { return 10, nil }); err != nil {
		t.Fatalf("SaveChannelBindings delete failed: %v", err)
	}
	rem, err := mgr.ListBindings(ctx, "gen-guard")
	if err != nil || len(rem) != 1 || rem[0].ID != nonReqBind.ID {
		t.Fatalf("expected only nonReqBind remaining after delete, got %+v err=%v", rem, err)
	}
}

func TestR2_1_AuditReasonErrorsAndSessionFields(t *testing.T) {
	initTestExtensionDB(t, "r2_1.db")
	ctx := context.Background()
	store := NewAuditStore(db.GetDB())

	fields := map[string]any{
		"userMessages":         5,
		"assistantTurns":       10,
		"assistantActionTurns": 6,
		"matchedToolCalls":     3,
		"userInputEstimate":    2,
		"reasoningBlocks":      1,
		"available":            true,
		"changed":              true,
		"patch_count":          2,
		"algorithmVersion":     "responses-v1",
		"source":               "outbound",
		"reason":               "action_turns_below_min",
		"unsafe_text":          "should be dropped",
	}
	if err := store.Record(ctx, model.ExtensionAudit{
		RequestID:   1001,
		ExtensionID: "coding-session-guard",
		Hook:        "beforeDispatch",
		Mode:        "enforce",
		Decision:    "skip_candidate",
		Reason:      "action_turns_below_min",
		ErrorCode:   "patch_replay_blocked",
		FieldsJSON:  EncodeAuditFields(fields),
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Record(ctx, model.ExtensionAudit{
		RequestID:   1002,
		ExtensionID: "bad-ext",
		Hook:        "beforeDispatch",
		Mode:        "enforce",
		Decision:    "skip_candidate",
		Reason:      "unsafe reason with spaces!",
		ErrorCode:   "unsafe error message!",
	}); err != nil {
		t.Fatal(err)
	}

	rows, err := store.List(ctx, AuditFilter{RequestID: 1001})
	if err != nil || len(rows) != 1 {
		t.Fatalf("list failed: err=%v len=%d", err, len(rows))
	}
	if rows[0].Reason != "action_turns_below_min" || rows[0].ErrorCode != "patch_replay_blocked" {
		t.Fatalf("expected preserved custom reason/error, got reason=%q err=%q", rows[0].Reason, rows[0].ErrorCode)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(rows[0].FieldsJSON), &decoded); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"userMessages", "assistantTurns", "assistantActionTurns", "matchedToolCalls", "userInputEstimate", "reasoningBlocks", "available", "changed", "patch_count", "algorithmVersion", "source", "reason"} {
		if _, ok := decoded[key]; !ok {
			t.Fatalf("expected audit field %q to be preserved in %s", key, rows[0].FieldsJSON)
		}
	}
	if _, leaked := decoded["unsafe_text"]; leaked {
		t.Fatalf("unsafe_text should have been filtered out")
	}

	rowsBad, err := store.List(ctx, AuditFilter{RequestID: 1002})
	if err != nil || len(rowsBad) != 1 {
		t.Fatal(err)
	}
	if rowsBad[0].Reason != "extension_decision" || rowsBad[0].ErrorCode != "extension_error" {
		t.Fatalf("expected fallback codes for unsafe tokens, got reason=%q err=%q", rowsBad[0].Reason, rowsBad[0].ErrorCode)
	}
}

func TestR2_3_DispatcherOriginalModelSkipScopeReserveQuotaAndReplay(t *testing.T) {
	initTestExtensionDB(t, "r2_3.db")
	ctx := context.Background()
	root := t.TempDir()

	// ValidateDecision Scope check
	if err := ValidateDecision(HookBeforeDispatch, &Decision{Action: ActionSkipCandidate, Reason: "r1", Scope: "key"}, NewPermissionSet([]Permission{PermRouteFilter})); err != nil {
		t.Fatalf("expected valid key scope: %v", err)
	}
	if err := ValidateDecision(HookBeforeDispatch, &Decision{Action: ActionSkipCandidate, Reason: "r1", Scope: "invalid"}, NewPermissionSet([]Permission{PermRouteFilter})); err == nil {
		t.Fatal("expected invalid scope to fail validation")
	}
	if err := ValidateDecision(HookBeforeDispatch, &Decision{Action: ActionPass, Scope: "key"}, NewPermissionSet([]Permission{PermRouteFilter})); err == nil {
		t.Fatal("expected scope on ActionPass to fail validation")
	}

	manifest := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: dispatch-ext
  name: Dispatch Ext
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
permissions:
  - request.read.outbound
  - request.write.outbound
  - route.filter
  - quota.reserve
hooks:
  - onOutboundRequest
  - beforeDispatch
`
	script := `
defineExtension({
  hooks: {
    onOutboundRequest(ctx) {
      if (ctx.patchContext && ctx.patchContext.attemptId === 99) {
        return ctx.pass();
      }
      return ctx.rewriteRequest([{ op: "add", path: "/x_patched", value: true }], "field_rewritten");
    },
    beforeDispatch(ctx) {
      if (ctx.requestModel === "skip-key-model") {
        return ctx.skipKey("key_bad", { reason: "key_bad" });
      }
      if (ctx.requestModel === "reserve-model") {
        return { action: "reserve_quota", reason: "need_quota", metrics: { custom_hits: 3 } };
      }
      return { action: "pass", metrics: { custom_pass: 1 } };
    }
  }
});
`
	writeTestPkg(t, root, "dispatch-ext", "1.0.0", manifest, script)
	mgr, err := NewManager(ctx, Options{Dir: root, DB: db.GetDB()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mgr.Shutdown)

	if _, err := mgr.Install(ctx, InstallInput{
		ID:                 "dispatch-ext",
		Version:            "1.0.0",
		GrantedPermissions: []Permission{PermRequestReadOutbound, PermRequestWriteOutbound, PermRouteFilter, PermQuotaReserve},
		Enable:             true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.CreateBinding(ctx, &model.ExtensionBinding{
		ExtensionID: "dispatch-ext",
		ScopeType:   "global",
		Enabled:     true,
		Mode:        "enforce",
		QuotaJSON:   `{"scope":"upstreamAccount","accountRef":"pool-r23","maxCalls":5}`,
	}); err != nil {
		t.Fatal(err)
	}

	snap := mgr.Snapshot()
	scope := BindingScope{ChannelID: 1, GroupID: 1, ModelName: "skip-key-model"}
	in := &HookContextInput{
		RequestID:        "5001",
		AttemptID:        1,
		PatchVersion:     1,
		ClientProtocol:   "openai/chat_completions",
		RequestModel:     "skip-key-model",
		OriginalModel:    "gpt-original-alias",
		OutboundProtocol: "openai/chat_completions",
	}

	// ProjectContext includes patchContext
	proj := ProjectContext(in, NewPermissionSet([]Permission{PermRouteFilter}), nil)
	if pc, ok := proj["patchContext"].(map[string]any); !ok || pc["attemptId"] != 1 || pc["patchVersion"] != int64(1) {
		t.Fatalf("unexpected patchContext: %#v", proj["patchContext"])
	}

	// Replay protection on onOutboundRequest
	hdrs := http.Header{}
	vOut1 := mgr.RunOnOutboundRequest(ctx, snap, scope, in, []byte(`{"model":"gpt"}`), hdrs, true)
	if !vOut1.BodyModified {
		t.Fatalf("expected first patch to apply, got %+v", vOut1)
	}
	vOutReplay := mgr.RunOnOutboundRequest(ctx, snap, scope, in, []byte(`{"model":"gpt"}`), hdrs, true)
	if vOutReplay.Action != ActionSkipCandidate || vOutReplay.Reason != "patch_replay_blocked" {
		t.Fatalf("expected patch_replay_blocked on duplicate version, got %+v", vOutReplay)
	}
	// Advancing PatchVersion succeeds
	in.PatchVersion = 2
	vOut2 := mgr.RunOnOutboundRequest(ctx, snap, scope, in, []byte(`{"model":"gpt"}`), hdrs, true)
	if !vOut2.BodyModified {
		t.Fatalf("expected patch with incremented version to apply, got %+v", vOut2)
	}

	// SkipScope = "key"
	vSkip := mgr.RunBeforeDispatch(ctx, snap, scope, in)
	if vSkip.Action != ActionSkipCandidate || vSkip.SkipScope != "key" {
		t.Fatalf("expected SkipScope=key, got action=%s scope=%q", vSkip.Action, vSkip.SkipScope)
	}

	// ActionReserveQuota + Decision.Metrics preservation
	inReserve := *in
	inReserve.RequestModel = "reserve-model"
	vRes := mgr.RunBeforeDispatch(ctx, snap, scope, &inReserve)
	if len(vRes.QuotaBindings) != 1 || !vRes.ReserveQuotaRequested {
		t.Fatalf("expected QuotaBindings & ReserveQuotaRequested, got %+v", vRes)
	}
	if vRes.Metrics["custom_hits"] != 3 {
		t.Fatalf("expected Verdict.Metrics preserved, got %+v", vRes.Metrics)
	}

	// RecordQuotaDecision with observe binding & OriginalModel persistence
	obsBinding := &CompiledBinding{
		Record: model.ExtensionBinding{ID: 77, ExtensionID: "dispatch-ext", Mode: "observe"},
	}
	mgr.RecordQuotaDecision(ctx, &inReserve, obsBinding, ActionSkipCandidate, "session_identity_unknown")

	audits, err := mgr.Audit().List(ctx, AuditFilter{RequestID: 5001})
	if err != nil || len(audits) == 0 {
		t.Fatalf("expected audits for request 5001, err=%v", err)
	}
	foundOrig := false
	foundObs := false
	for _, a := range audits {
		if a.OriginalModel == "gpt-original-alias" {
			foundOrig = true
		}
		if a.Mode == "observe" && a.Reason == "session_identity_unknown" {
			foundObs = true
		}
	}
	if !foundOrig || !foundObs {
		t.Fatalf("expected OriginalModel and observe quota audit, got %+v", audits)
	}
}

func TestR2_4_ExecuteNamedFunctionSingleTimeoutAndMaxProjectedContextBytes(t *testing.T) {
	// 1. Single timeout across init + function in ExecuteNamedFunction
	manifest := &Manifest{
		APIVersion:  SupportedAPIVersion,
		Kind:        SupportedKind,
		Metadata:    ManifestMetadata{ID: "fn-timeout", Name: "Fn Timeout", Version: "1.0.0"},
		Runtime:     ManifestRuntime{Type: "javascript", Entrypoint: "main.js", TimeoutMS: 40},
		Permissions: []Permission{PermStateKVRead},
		Actions:     []ManifestAction{{Name: "slow", Function: "slowFn"}},
	}
	compiled, err := CompileJavaScript(manifest, `
defineExtension({
  actions: {
    slowFn(ctx) {
      while (true) {}
    }
  }
});`, "d-fn")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, _, err = ExecuteNamedFunction(context.Background(), compiled, "actions", "slowFn", map[string]any{}, NewPermissionSet(manifest.Permissions), HostCallbacks{})
	if !errors.Is(err, errExecTimeout) {
		t.Fatalf("expected errExecTimeout from ExecuteNamedFunction, got %v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("ExecuteNamedFunction timeout took too long: %v", elapsed)
	}

	// 2. ProjectContext enforces MaxProjectedContextBytes deterministically
	bigPad := strings.Repeat("a", 3<<20) // 3 MiB per body -> 3 bodies = 9 MiB > 6 MiB limit
	bigJSON := []byte(`{"model":"gpt","messages":[{"role":"user","content":"` + bigPad + `"}]}`)
	in := &HookContextInput{
		RequestID:        "900",
		ClientProtocol:   "openai/chat_completions",
		RequestModel:     "gpt",
		RawInboundBody:   bigJSON,
		NormalizedBody:   bigJSON,
		OutboundProtocol: "openai/chat_completions",
		OutboundBody:     bigJSON,
		OutboundIsJSON:   true,
	}
	perms := NewPermissionSet([]Permission{PermRequestReadRaw, PermRequestReadNormalized, PermRequestReadOutbound})
	projected := ProjectContext(in, perms, nil)
	encoded, err := json.Marshal(projected)
	if err != nil {
		t.Fatal(err)
	}
	if len(encoded) > MaxProjectedContextBytes {
		t.Fatalf("projected context size %d exceeds MaxProjectedContextBytes %d", len(encoded), MaxProjectedContextBytes)
	}
	inboundMap := projected["inbound"].(map[string]any)
	if inboundMap["rawBodyAvailable"] != false || inboundMap["rawBodyUnavailableReason"] != "context_size_limit" {
		t.Fatalf("expected rawBody to be trimmed with context_size_limit, got avail=%v reason=%v", inboundMap["rawBodyAvailable"], inboundMap["rawBodyUnavailableReason"])
	}
}

func TestR3_3_DiffDryRunResults(t *testing.T) {
	u1, u2 := 1, 2
	a := &DryRunResult{
		Analysis: conversation.Analysis{
			Available: true, AlgorithmVersion: "responses-v1", UserMessages: 2,
			AssistantTurns: 3, AssistantActionTurns: 2, MatchedToolCalls: 1, ReasoningBlocks: 0,
			UserInputEstimate: &u1,
		},
		Decision:     &Decision{Action: ActionSkipCandidate, Reason: "r1", Audit: map[string]any{"actionTurns": 2}},
		HeadersPatch: []HeaderPatchOp{{Op: "set", Name: "X-Tag", Value: "v1"}},
	}
	b := &DryRunResult{
		Analysis: conversation.Analysis{
			Available: true, AlgorithmVersion: "responses-v1", UserMessages: 3,
			AssistantTurns: 4, AssistantActionTurns: 2, MatchedToolCalls: 2, ReasoningBlocks: 1,
			UserInputEstimate: &u2,
		},
		Decision:     &Decision{Action: ActionSkipCandidate, Reason: "r1", Audit: map[string]any{"actionTurns": 4}},
		HeadersPatch: []HeaderPatchOp{{Op: "set", Name: "X-Tag", Value: "v2"}},
	}
	diffs := diffDryRunResults(a, b)
	joined := strings.Join(diffs, "\n")
	for _, want := range []string{"decision.audit.actionTurns", "analysis.userMessages", "analysis.assistantTurns", "analysis.matchedToolCalls", "analysis.reasoningBlocks", "analysis.userInputEstimate", "headers_patch changed"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected %q in diffs, got:\n%s", want, joined)
		}
	}
}

func TestR4_1_AllBusinessProvidersAndScopes(t *testing.T) {
	initTestExtensionDB(t, "r4_1.db")
	ctx := context.Background()
	root := t.TempDir()

	manifest := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: biz-providers
  name: Biz Providers
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
permissions:
  - config.read
providers:
  - point: group.rank
    function: rankGroup
    scope: group:5
  - point: model.discover
    function: discoverModels
    scope: channel:8
  - point: stats.dimension
    function: statsDims
    scope: global
  - point: notify.dispatch
    function: sendNotify
    scope: global
`
	script := `
defineExtension({
  providers: {
    rankGroup(ctx) {
      // Attempt to inject unauthorized channel 999 -> host must filter it out.
      return { order: [999, 20, 10] };
    },
    discoverModels(ctx) {
      return { models: ["m-custom-1", "m-custom-2"], replace: true };
    },
    statsDims(ctx) {
      return { dimensions: [{ name: "tenant_tier", label: "Tenant Tier", values: ["gold", "silver"] }] };
    },
    sendNotify(ctx) {
      return { delivered: true, channel: "webhook-ext" };
    }
  }
});
`
	writeTestPkg(t, root, "biz-providers", "1.0.0", manifest, script)
	mgr, err := NewManager(ctx, Options{Dir: root, DB: db.GetDB()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mgr.Shutdown)

	if _, err := mgr.Install(ctx, InstallInput{
		ID:                 "biz-providers",
		Version:            "1.0.0",
		GrantedPermissions: []Permission{PermConfigRead},
		Enable:             true,
	}); err != nil {
		t.Fatal(err)
	}

	rankRes, err := mgr.InvokeGroupRank(ctx, GroupRankInput{
		GroupID: 5,
		Candidates: []CandidateSummary{
			{ChannelID: 10, ModelName: "gpt"},
			{ChannelID: 20, ModelName: "gpt"},
		},
	})
	if err != nil || rankRes == nil || !slices.Equal(rankRes.Order, []int{20, 10}) {
		t.Fatalf("unexpected group.rank result: %+v err=%v", rankRes, err)
	}
	// Non-matching group 6 must fallback nil
	if miss, _ := mgr.InvokeGroupRank(ctx, GroupRankInput{GroupID: 6, Candidates: []CandidateSummary{{ChannelID: 10}}}); miss != nil {
		t.Fatalf("expected nil for non-matching group scope, got %+v", miss)
	}

	discRes, err := mgr.InvokeModelDiscover(ctx, ModelDiscoverInput{ChannelID: 8, FetchedModels: []string{"m-old"}})
	if err != nil || discRes == nil || !discRes.Replace || !slices.Equal(discRes.Models, []string{"m-custom-1", "m-custom-2"}) {
		t.Fatalf("unexpected model.discover result: %+v err=%v", discRes, err)
	}

	dimRes, err := mgr.InvokeStatsDimension(ctx, StatsDimensionInput{StartDate: "2026-01-01", EndDate: "2026-01-02"})
	if err != nil || dimRes == nil || len(dimRes.Dimensions) != 1 || dimRes.Dimensions[0].Name != "tenant_tier" {
		t.Fatalf("unexpected stats.dimension result: %+v err=%v", dimRes, err)
	}

	notiRes, err := mgr.InvokeNotifyDispatch(ctx, NotifyDispatchInput{
		EventType: "circuit_open",
		Severity:  "warning",
		Title:     "Channel tripped",
		Summary:   "Channel 1 tripped",
		Metadata:  map[string]any{"channelId": 1, "api_key": "secret-must-strip"},
	})
	if err != nil || notiRes == nil || !notiRes.Delivered || notiRes.Channel != "webhook-ext" {
		t.Fatalf("unexpected notify.dispatch result: %+v err=%v", notiRes, err)
	}
}

func TestR4_4_DomainEventBusSanitizationAndShutdownDrain(t *testing.T) {
	initTestExtensionDB(t, "r4_4.db")
	ctx := context.Background()
	root := t.TempDir()

	manifest := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: event-sub
  name: Event Subscriber
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
permissions:
  - events.subscribe
  - state.kv.write
  - state.kv.read
subscriptions:
  - event: channel.created
    function: onChannelCreated
`
	script := `
defineExtension({
  events: {
    onChannelCreated(ctx) {
      if (ctx.state && ctx.state.put) {
        ctx.state.put("last_event", {
          event: ctx.event,
          hasSecret: Boolean(ctx.payload && (ctx.payload.channel_key || ctx.payload.custom_header || ctx.payload.api_key)),
          name: ctx.payload && ctx.payload.name
        });
      }
    }
  }
});
`
	writeTestPkg(t, root, "event-sub", "1.0.0", manifest, script)

	// Verify ui-only with subscriptions is rejected.
	if _, err := ParseManifestBytes([]byte(`
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: bad-ui-ev
  name: Bad UI Ev
  version: 1.0.0
permissions:
  - events.subscribe
subscriptions:
  - event: channel.created
    function: fn
ui:
  settings: {}
`)); err == nil {
		t.Fatal("expected ui-only with subscriptions to fail validation")
	}

	mgr, err := NewManager(ctx, Options{Dir: root, DB: db.GetDB()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Install(ctx, InstallInput{
		ID:                 "event-sub",
		Version:            "1.0.0",
		GrantedPermissions: []Permission{PermEventsSubscribe, PermStateKVWrite, PermStateKVRead},
		Enable:             true,
	}); err != nil {
		t.Fatal(err)
	}

	mgr.PublishEvent(DomainEvent{
		Name: EventChannelCreated,
		Payload: map[string]any{
			"channelId":     12,
			"name":          "prod-chan",
			"channel_key":   "sk-top-secret",
			"custom_header": "Bearer x",
			"api_key":       "secret-ak",
		},
	})

	// Shutdown drains queued events deterministically.
	mgr.Shutdown()

	val, _, ok, err := mgr.State().KVGet(ctx, "event-sub", "default", "last_event")
	if err != nil || !ok {
		t.Fatalf("expected subscriber to write KV on Shutdown drain, ok=%v err=%v", ok, err)
	}
	obj := val.(map[string]any)
	if obj["event"] != EventChannelCreated || obj["name"] != "prod-chan" || obj["hasSecret"] != false {
		t.Fatalf("unexpected sanitized event payload in KV: %+v", obj)
	}
	stats := mgr.EventBusStats()
	if stats.Enqueued != 1 || stats.Processed != 1 || stats.Dropped != 0 {
		t.Fatalf("unexpected event bus stats: %+v", stats)
	}
}

func TestR4_5_MetricsCollectorQuantilesAndQuotaCounters(t *testing.T) {
	initTestExtensionDB(t, "r4_5.db")
	ctx := context.Background()
	root := t.TempDir()

	manifest := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: metrics-ext
  name: Metrics Ext
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
permissions:
  - route.filter
hooks:
  - beforeDispatch
`
	writeTestPkg(t, root, "metrics-ext", "1.0.0", manifest, `
defineExtension({
  hooks: {
    beforeDispatch(ctx) {
      if (ctx.requestModel === "bad") {
        return { action: "skip_candidate", reason: "bad_model", metrics: { custom_score: 2 } };
      }
      if (ctx.requestModel === "throw") {
        throw new Error("boom");
      }
      return { action: "pass", metrics: { custom_score: 5 } };
    }
  }
});`)

	mgr, err := NewManager(ctx, Options{Dir: root, DB: db.GetDB()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mgr.Shutdown)

	if _, err := mgr.Install(ctx, InstallInput{
		ID:                 "metrics-ext",
		Version:            "1.0.0",
		GrantedPermissions: []Permission{PermRouteFilter},
		Enable:             true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.CreateBinding(ctx, &model.ExtensionBinding{
		ExtensionID: "metrics-ext",
		ScopeType:   "global",
		Enabled:     true,
		Mode:        "enforce",
	}); err != nil {
		t.Fatal(err)
	}

	snap := mgr.Snapshot()
	mgr.RunBeforeDispatch(ctx, snap, BindingScope{ChannelID: 1}, &HookContextInput{RequestID: "1", RequestModel: "ok"})
	mgr.RunBeforeDispatch(ctx, snap, BindingScope{ChannelID: 1}, &HookContextInput{RequestID: "2", RequestModel: "bad"})
	mgr.RunBeforeDispatch(ctx, snap, BindingScope{ChannelID: 1}, &HookContextInput{RequestID: "3", RequestModel: "throw"})

	mgr.RecordRouteEvaluation(false)
	mgr.RecordRouteEvaluation(true)
	mgr.RecordQuotaDiscrepancy()

	lease, ok, err := mgr.State().ReserveQuota(ctx, ReserveQuotaInput{
		ExtensionID:  "metrics-ext",
		QuotaScopeID: "upstreamAccount:m1",
		SessionRef:   ComputeSessionRef("metrics-ext", "upstreamAccount:m1", "s1"),
		MaxCalls:     5,
		DispatchID:   "m-d-1",
	})
	if err != nil || !ok {
		t.Fatal(err)
	}
	if charged, err := mgr.State().ChargeQuota(ctx, lease.DispatchID); err != nil || !charged {
		t.Fatal(err)
	}
	if err := mgr.State().SettleQuota(ctx, lease.DispatchID, QuotaCompleted); err != nil {
		t.Fatal(err)
	}

	ms := mgr.MetricsSnapshot()
	if ms.Route.Evaluations != 2 || ms.Route.Exhausted != 1 || ms.Route.ExhaustedRate != 0.5 {
		t.Fatalf("unexpected route metrics: %+v", ms.Route)
	}
	if ms.Quota.ChargedCalls != 1 || ms.Quota.CompletedCalls != 1 || ms.Quota.UpstreamDiscrepancyCount != 1 {
		t.Fatalf("unexpected quota metrics: %+v", ms.Quota)
	}
	if len(ms.Hooks) == 0 {
		t.Fatal("expected hook metrics entries")
	}
	var hm *HookMetricsSnapshot
	for i := range ms.Hooks {
		if ms.Hooks[i].ExtensionID == "metrics-ext" && ms.Hooks[i].Hook == string(HookBeforeDispatch) {
			hm = &ms.Hooks[i]
			break
		}
	}
	if hm == nil || hm.TotalCalls != 3 || hm.ErrorCalls != 1 {
		t.Fatalf("unexpected hook metrics: %+v", hm)
	}
	if hm.SkipCounts["bad_model"] != 1 || hm.CustomMetrics["custom_score"] != 7 {
		t.Fatalf("unexpected skipCounts or customMetrics: %+v", hm)
	}
	if hm.DurationMSP50 <= 0 && hm.DurationMSP99 < hm.DurationMSP50 {
		t.Fatalf("unexpected quantile ordering: p50=%f p95=%f p99=%f", hm.DurationMSP50, hm.DurationMSP95, hm.DurationMSP99)
	}
}

func TestR4_6_DeclarativeRoutingPolicyLifecycleEvaluationAndExport(t *testing.T) {
	initTestExtensionDB(t, "r4_6.db")
	ctx := context.Background()

	// Validation checks: minTurns < maxTurns
	badYAML := `
apiVersion: octopus.extension/v1
kind: RoutingPolicy
metadata:
  id: bad-range
  version: 1
session:
  minTurns: 20
  maxTurns: 10
decision:
  before_min: skip_candidate
`
	if _, err := ParseRoutingPolicyBytes([]byte(badYAML)); err == nil {
		t.Fatal("expected minTurns >= maxTurns to be rejected")
	}

	mgr, err := NewManager(ctx, Options{Dir: t.TempDir(), DB: db.GetDB()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mgr.Shutdown)

	policyYAML := `
apiVersion: octopus.extension/v1
kind: RoutingPolicy
metadata:
  id: session-window-routing
  version: 2
  name: Session Window Routing
  enabled: true
  priority: 50
match:
  channel_ids: [12]
  model_names: [gpt-6.3-astra]
session:
  identity: header:X-Octopus-Session-ID
  minTurns: 2
  maxTurns: 5
  minUserMessages: 1
  requireToolCalls: true
decision:
  before_min: skip_candidate
  at_max: reject_request
  unknown: skip_candidate
`
	rec, err := mgr.UpsertRoutingPolicy(ctx, RoutingPolicyUpsertInput{PolicyYAML: policyYAML})
	if err != nil {
		t.Fatalf("UpsertRoutingPolicy failed: %v", err)
	}
	if rec.Revision != 1 || rec.ID != "session-window-routing" {
		t.Fatalf("unexpected saved policy: %+v", rec)
	}

	// Zero JS extensions installed, yet Snapshot must report candidate work & outbound conversation needed!
	snap := mgr.Snapshot()
	scope := BindingScope{ChannelID: 12, ModelName: "gpt-6.3-astra"}
	if !snap.HasAnyActiveOrRequired || !snap.HasCandidateWork(scope) || !snap.NeedsOutboundConversation(scope) || !snap.HasPolicyFor(scope) {
		t.Fatal("pure RoutingPolicy must activate HasAnyActiveOrRequired, HasCandidateWork, NeedsOutboundConversation and HasPolicyFor")
	}
	if snap.HasPolicyFor(BindingScope{ChannelID: 99, ModelName: "gpt-6.3-astra"}) {
		t.Fatal("HasPolicyFor should return false for non-matching scope")
	}
	disabledSnap := *snap
	disabledSnap.DisableExtensions = true
	if disabledSnap.HasPolicyFor(scope) || (*Snapshot)(nil).HasPolicyFor(scope) {
		t.Fatal("HasPolicyFor must return false when extensions are disabled or snapshot is nil")
	}

	// 1. Missing header:X-Octopus-Session-ID -> unknown -> skip_candidate (policy_unknown)
	bodyShort := []byte(`{
		"model":"gpt-6.3-astra",
		"input":[
			{"type":"message","role":"user","content":"hello"},
			{"type":"message","role":"assistant","content":"hi"}
		]
	}`)
	inNoHdr := &HookContextInput{
		RequestID:      "7001",
		OriginalModel:  "gpt-6.3-astra",
		InboundHeaders: http.Header{},
		OutboundConv:   conversation.NewSnapshot("openai/responses", bodyShort, conversation.SourceOutbound, conversation.AnalyzeOptions{}),
	}
	vUnknown := mgr.RunBeforeDispatch(ctx, snap, scope, inNoHdr)
	if vUnknown.Action != ActionSkipCandidate || vUnknown.Reason != "policy_unknown" || vUnknown.ExtensionID != "policy:session-window-routing" {
		t.Fatalf("expected policy_unknown skip_candidate, got %+v", vUnknown)
	}

	// 2. Trusted header present, turns=1 < minTurns=2 -> policy_before_min
	hdrs := http.Header{}
	hdrs.Set("X-Octopus-Session-ID", "sess-ok")
	inBeforeMin := *inNoHdr
	inBeforeMin.RequestID = "7002"
	inBeforeMin.InboundHeaders = hdrs
	vBeforeMin := mgr.RunBeforeDispatch(ctx, snap, scope, &inBeforeMin)
	if vBeforeMin.Action != ActionSkipCandidate || vBeforeMin.Reason != "policy_before_min" {
		t.Fatalf("expected policy_before_min, got %+v", vBeforeMin)
	}

	// 3. Passing policy (2 action turns, 1 user message, 1 matched tool call)
	bodyPass := []byte(`{
		"model":"gpt-6.3-astra",
		"input":[
			{"type":"message","role":"user","content":"run"},
			{"type":"function_call","call_id":"c1"},
			{"type":"function_call_output","call_id":"c1"},
			{"type":"message","role":"assistant","content":"done"}
		]
	}`)
	inPass := &HookContextInput{
		RequestID:      "7003",
		OriginalModel:  "gpt-6.3-astra",
		InboundHeaders: hdrs,
		OutboundConv:   conversation.NewSnapshot("openai/responses", bodyPass, conversation.SourceOutbound, conversation.AnalyzeOptions{}),
	}
	vPass := mgr.RunBeforeDispatch(ctx, snap, scope, inPass)
	if vPass.Action != ActionPass {
		t.Fatalf("expected policy_pass, got %+v", vPass)
	}

	// 4. Verify audit stored with extension_id = "policy:session-window-routing" & sanitized FieldsJSON
	audits, err := mgr.Audit().List(ctx, AuditFilter{RequestID: 7003})
	if err != nil || len(audits) != 1 {
		t.Fatalf("expected 1 policy audit, got %+v err=%v", audits, err)
	}
	if audits[0].ExtensionID != "policy:session-window-routing" || audits[0].ExtensionVersion != strconv.Itoa(2) || audits[0].Reason != "policy_pass" || audits[0].OriginalModel != "gpt-6.3-astra" {
		t.Fatalf("unexpected policy audit: %+v", audits[0])
	}
	if !strings.Contains(audits[0].FieldsJSON, `"matchedToolCalls":1`) {
		t.Fatalf("expected matchedToolCalls in policy audit FieldsJSON: %s", audits[0].FieldsJSON)
	}

	// 5. ExportConfiguration / ImportConfiguration roundtrip & delete-restore compatibility
	exported, err := mgr.ExportConfiguration(ctx)
	if err != nil || len(exported.RoutingPolicies) != 1 {
		t.Fatalf("ExportConfiguration failed: err=%v policies=%d", err, len(exported.RoutingPolicies))
	}
	exportedBundle, err := mgr.ExportRoutingPolicies(ctx)
	if err != nil || len(exportedBundle.Policies) != 1 || exportedBundle.Policies[0].Revision != 1 {
		t.Fatalf("ExportRoutingPolicies failed: err=%v bundle=%+v", err, exportedBundle)
	}
	if _, err := mgr.ImportConfiguration(ctx, *exported); err != nil {
		t.Fatalf("ImportConfiguration with routing policies failed: %v", err)
	}
	// Revision bumped to 2; single-policy UpsertRoutingPolicy still enforces optimistic locking.
	staleRev := int64(1)
	if _, err := mgr.UpsertRoutingPolicy(ctx, RoutingPolicyUpsertInput{
		ExpectedRevision: &staleRev,
		PolicyYAML:       policyYAML,
	}); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("expected ErrRevisionConflict on stale UpsertRoutingPolicy, got %v", err)
	}
	// Delete with wrong revision fails, correct revision succeeds.
	if err := mgr.DeleteRoutingPolicy(ctx, "session-window-routing", 1); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("expected ErrRevisionConflict on stale policy delete, got %v", err)
	}
	if err := mgr.DeleteRoutingPolicy(ctx, "session-window-routing", 2); err != nil {
		t.Fatalf("DeleteRoutingPolicy failed: %v", err)
	}
	// Re-importing exported bundle/config after deletion must restore cleanly (no 409 Conflict).
	impRes, err := mgr.ImportRoutingPolicies(ctx, *exportedBundle)
	if err != nil || len(impRes.Created) != 1 || impRes.Created[0] != "session-window-routing" {
		t.Fatalf("ImportRoutingPolicies restore after delete failed: res=%+v err=%v", impRes, err)
	}
	if _, err := mgr.ImportConfiguration(ctx, *exported); err != nil {
		t.Fatalf("ImportConfiguration restore after delete failed: %v", err)
	}
}

func TestR4_6_RoutingPolicyCrossDBImportAndSQLiteBusyRetry(t *testing.T) {
	ctx := context.Background()

	// Source DB: export policy with Revision >= 1
	if err := db.InitDB("sqlite", filepath.Join(t.TempDir(), "src_policy.db"), false); err != nil {
		t.Fatal(err)
	}
	srcMgr, err := NewManager(ctx, Options{Dir: t.TempDir(), DB: db.GetDB()})
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	policyYAML := `
apiVersion: octopus.extension/v1
kind: RoutingPolicy
metadata:
  id: cross-db-policy
  version: 1
  enabled: true
  priority: 10
match:
  group_ids: [3]
session:
  minTurns: 1
  maxTurns: 4
decision:
  before_min: skip_candidate
  at_max: skip_candidate
  unknown: pass
`
	if _, err := srcMgr.UpsertRoutingPolicy(ctx, RoutingPolicyUpsertInput{PolicyYAML: policyYAML}); err != nil {
		srcMgr.Shutdown()
		_ = db.Close()
		t.Fatal(err)
	}
	bundle, err := srcMgr.ExportRoutingPolicies(ctx)
	cfgExport, cfgErr := srcMgr.ExportConfiguration(ctx)
	srcMgr.Shutdown()
	_ = db.Close()
	if err != nil || cfgErr != nil || len(bundle.Policies) != 1 || bundle.Policies[0].Revision < 1 {
		t.Fatalf("source export failed: err=%v cfgErr=%v bundle=%+v", err, cfgErr, bundle)
	}

	// Fresh target DB #1: ImportRoutingPolicies must succeed without 409 Conflict
	if err := db.InitDB("sqlite", filepath.Join(t.TempDir(), "dst_policy_1.db"), false); err != nil {
		t.Fatal(err)
	}
	dstMgr1, err := NewManager(ctx, Options{Dir: t.TempDir(), DB: db.GetDB()})
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	res1, err := dstMgr1.ImportRoutingPolicies(ctx, *bundle)
	dstSnap1 := dstMgr1.Snapshot()
	hasPolicy := dstSnap1.HasPolicyFor(BindingScope{GroupID: 3})
	dstMgr1.Shutdown()
	_ = db.Close()
	if err != nil || len(res1.Created) != 1 || !hasPolicy {
		t.Fatalf("cross-DB ImportRoutingPolicies failed: err=%v res=%+v hasPolicy=%v", err, res1, hasPolicy)
	}

	// Fresh target DB #2: ImportConfiguration must succeed without 409 Conflict
	if err := db.InitDB("sqlite", filepath.Join(t.TempDir(), "dst_policy_2.db"), false); err != nil {
		t.Fatal(err)
	}
	dstMgr2, err := NewManager(ctx, Options{Dir: t.TempDir(), DB: db.GetDB()})
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	res2, err := dstMgr2.ImportConfiguration(ctx, *cfgExport)
	dstMgr2.Shutdown()
	_ = db.Close()
	if err != nil || len(res2.AppliedPolicies) != 1 || res2.AppliedPolicies[0] != "cross-db-policy" {
		t.Fatalf("cross-DB ImportConfiguration failed: err=%v res=%+v", err, res2)
	}

	// SQLITE_BUSY bounded retry helper verification
	attempts := 0
	if err := retrySQLiteBusy(ctx, true, func() error {
		attempts++
		if attempts < 3 {
			return errors.New("database is locked (SQLITE_BUSY)")
		}
		return nil
	}); err != nil || attempts != 3 {
		t.Fatalf("expected retrySQLiteBusy to succeed on 3rd attempt, err=%v attempts=%d", err, attempts)
	}
	nonBusyAttempts := 0
	if err := retrySQLiteBusy(ctx, true, func() error {
		nonBusyAttempts++
		return errors.New("constraint failed")
	}); err == nil || nonBusyAttempts != 1 {
		t.Fatalf("non-busy error should not retry: err=%v attempts=%d", err, nonBusyAttempts)
	}
}
