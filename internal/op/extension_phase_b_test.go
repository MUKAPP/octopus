package op

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bestruirui/octopus/internal/conf"
	"github.com/bestruirui/octopus/internal/db"
	"github.com/bestruirui/octopus/internal/extension"
	"github.com/bestruirui/octopus/internal/extension/conversation"
	"github.com/bestruirui/octopus/internal/model"
)

func TestPhaseBGenerationAndBackupBackfill(t *testing.T) {
	if err := db.InitDB("sqlite", filepath.Join(t.TempDir(), "op_gen.db"), false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		channelCache.Clear()
		channelKeyCache.Clear()
		groupCache.Clear()
		groupMap.Clear()
		apiKeyCache.Clear()
		apiKeyIDMap.Clear()
		_ = db.Close()
	})
	if err := InitCache(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	ch := &model.Channel{Name: "gen-ch", Type: "openai/chat_completions", RateMultiplier: 1}
	if err := ChannelCreate(ch, ctx); err != nil {
		t.Fatalf("ChannelCreate: %v", err)
	}
	if ch.Generation <= 0 {
		t.Fatalf("expected positive channel generation, got %d", ch.Generation)
	}

	grp := &model.Group{Name: "gen-grp", Mode: model.GroupModeRoundRobin}
	if err := GroupCreate(grp, ctx); err != nil {
		t.Fatalf("GroupCreate: %v", err)
	}
	if grp.Generation <= 0 {
		t.Fatalf("expected positive group generation, got %d", grp.Generation)
	}

	ak := &model.APIKey{Name: "gen-key", APIKey: "sk-gen-1", Enabled: true}
	if err := APIKeyCreate(ak, ctx); err != nil {
		t.Fatalf("APIKeyCreate: %v", err)
	}
	origKeyGen := ak.Generation
	if origKeyGen <= 0 {
		t.Fatalf("expected positive api key generation, got %d", origKeyGen)
	}

	// APIKeyUpdate without Generation must preserve existing Generation.
	if err := APIKeyUpdate(&model.APIKey{ID: ak.ID, Name: "gen-key-renamed", Enabled: true}, ctx); err != nil {
		t.Fatalf("APIKeyUpdate: %v", err)
	}
	gotKey, err := APIKeyGet(ak.ID, ctx)
	if err != nil {
		t.Fatalf("APIKeyGet: %v", err)
	}
	if gotKey.Generation != origKeyGen {
		t.Fatalf("expected preserved key generation %d, got %d", origKeyGen, gotKey.Generation)
	}

	// DBImportIncremental backfills Generation > 0 for legacy rows with Generation == 0.
	dump := &model.DBDump{
		Version:  dbDumpVersion,
		Channels: []model.Channel{{ID: 101, Name: "imp-ch", Type: "openai/chat_completions", RateMultiplier: 1}},
		Groups:   []model.Group{{ID: 101, Name: "imp-grp", Mode: model.GroupModeRoundRobin}},
		APIKeys:  []model.APIKey{{ID: 101, Name: "imp-ak", APIKey: "sk-imp-101", Enabled: true}},
	}
	if _, err := DBImportIncremental(ctx, dump); err != nil {
		t.Fatalf("DBImportIncremental: %v", err)
	}
	var impCh model.Channel
	var impGrp model.Group
	var impKey model.APIKey
	if err := db.GetDB().First(&impCh, 101).Error; err != nil || impCh.Generation <= 0 {
		t.Fatalf("imported channel generation invalid: err=%v gen=%d", err, impCh.Generation)
	}
	if err := db.GetDB().First(&impGrp, 101).Error; err != nil || impGrp.Generation <= 0 {
		t.Fatalf("imported group generation invalid: err=%v gen=%d", err, impGrp.Generation)
	}
	if err := db.GetDB().First(&impKey, 101).Error; err != nil || impKey.Generation <= 0 {
		t.Fatalf("imported api_key generation invalid: err=%v gen=%d", err, impKey.Generation)
	}
}

func TestPhaseBClientProfileOnlineSync(t *testing.T) {
	if err := db.InitDB("sqlite", filepath.Join(t.TempDir(), "op_profile.db"), false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		conf.AppConfig.Extensions.ClientProfile = conf.ExtensionClientProfile{}
		conversation.SetDefaultClientProfile(nil)
		settingCache.Clear()
		_ = db.Close()
	})
	conf.AppConfig.Extensions.ClientProfile = conf.ExtensionClientProfile{
		ExactAutoUserTexts:  []string{"[cfg-auto]"},
		AutoUserWrapperTags: []string{"cfg_tag"},
	}
	if err := InitCache(); err != nil {
		t.Fatal(err)
	}
	p := conversation.DefaultClientProfile()
	if len(p.ExactAutoUserTexts) != 1 || p.ExactAutoUserTexts[0] != "[cfg-auto]" {
		t.Fatalf("expected config ExactAutoUserTexts, got %#v", p.ExactAutoUserTexts)
	}
	if len(p.AutoUserWrapperTags) != 1 || p.AutoUserWrapperTags[0] != "cfg_tag" {
		t.Fatalf("expected config AutoUserWrapperTags, got %#v", p.AutoUserWrapperTags)
	}

	// Setting override updates DefaultClientProfile immediately.
	if err := SettingSetString(model.SettingKeyExtensionClientProfile, `{"exactAutoUserTexts":["[setting-auto]"],"trustedSourceKeys":["x-src"]}`); err != nil {
		t.Fatalf("SettingSetString: %v", err)
	}
	p2 := conversation.DefaultClientProfile()
	if len(p2.ExactAutoUserTexts) != 1 || p2.ExactAutoUserTexts[0] != "[setting-auto]" {
		t.Fatalf("expected setting ExactAutoUserTexts override, got %#v", p2.ExactAutoUserTexts)
	}
	if len(p2.TrustedSourceKeys) != 1 || p2.TrustedSourceKeys[0] != "x-src" {
		t.Fatalf("expected setting TrustedSourceKeys override, got %#v", p2.TrustedSourceKeys)
	}
	// Unspecified field in setting inherits config value.
	if len(p2.AutoUserWrapperTags) != 1 || p2.AutoUserWrapperTags[0] != "cfg_tag" {
		t.Fatalf("expected AutoUserWrapperTags fallback to config, got %#v", p2.AutoUserWrapperTags)
	}

	// Clearing both restores built-in defaults.
	conf.AppConfig.Extensions.ClientProfile = conf.ExtensionClientProfile{}
	if err := SettingSetString(model.SettingKeyExtensionClientProfile, ""); err != nil {
		t.Fatalf("SettingSetString clear: %v", err)
	}
	p3 := conversation.DefaultClientProfile()
	builtIn := conversation.BuiltInClientProfile()
	if len(p3.ExactAutoUserTexts) != len(builtIn.ExactAutoUserTexts) || p3.ExactAutoUserTexts[0] != builtIn.ExactAutoUserTexts[0] {
		t.Fatalf("expected built-in ClientProfile restored, got %#v", p3)
	}
}

func TestPhaseBPostCommitDomainEventsAndProviders(t *testing.T) {
	if err := db.InitDB("sqlite", filepath.Join(t.TempDir(), "op_events.db"), false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		channelCache.Clear()
		channelKeyCache.Clear()
		groupCache.Clear()
		groupMap.Clear()
		apiKeyCache.Clear()
		apiKeyIDMap.Clear()
		llmModelCache.Clear()
		settingCache.Clear()
		_ = db.Close()
	})
	if err := InitCache(); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	pkgDir := filepath.Join(root, "evt-prov-ext", "1.0.0")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: evt-prov-ext
  name: Event And Provider Ext
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
  timeoutMs: 500
permissions:
  - events.subscribe
  - state.kv.read
  - state.kv.write
subscriptions:
  - event: channel.created
    function: onEvent
  - event: channel.updated
    function: onEvent
  - event: channel.enabled
    function: onEvent
  - event: channel.deleted
    function: onEvent
  - event: group.created
    function: onEvent
  - event: group.deleted
    function: onEvent
  - event: apikey.created
    function: onEvent
  - event: apikey.deleted
    function: onEvent
  - event: model.updated
    function: onEvent
  - event: model.deleted
    function: onEvent
  - event: setting.updated
    function: onEvent
providers:
  - point: stats.dimension
    function: extraDimensions
  - point: notify.dispatch
    function: dispatchNotify
`
	script := `
defineExtension({
  events: {
    onEvent(ctx) {
      var cur = ctx.state.get("events");
      var list = (cur && cur.value) ? cur.value : [];
      list.push({ event: ctx.event, payload: ctx.payload });
      ctx.state.put("events", list);
    }
  },
  providers: {
    extraDimensions(ctx) {
      return {
        dimensions: [
          { name: "tenant_tier", label: "Tenant Tier", values: ["free", "pro"] }
        ]
      };
    },
    dispatchNotify(ctx) {
      var cur = ctx.state.get("notifications");
      var notes = (cur && cur.value) ? cur.value : [];
      notes.push({ eventType: ctx.eventType, severity: ctx.severity, metadata: ctx.metadata });
      ctx.state.put("notifications", notes);
      return { delivered: true, channel: "test-sink" };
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

	mgr, err := extension.NewManager(context.Background(), extension.Options{Dir: root, DB: db.GetDB()})
	if err != nil {
		t.Fatal(err)
	}
	extension.SetDefaultManager(mgr)
	t.Cleanup(func() {
		mgr.Shutdown()
		extension.SetDefaultManager(nil)
	})

	if _, err := mgr.Install(context.Background(), extension.InstallInput{
		ID:                 "evt-prov-ext",
		Version:            "1.0.0",
		GrantedPermissions: []extension.Permission{extension.PermEventsSubscribe, extension.PermStateKVRead, extension.PermStateKVWrite},
		Enable:             true,
	}); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	// 1. Test stats.dimension provider.
	dims, err := StatsAnalyticsDimensionsGetForRange(ctx, nil, nil)
	if err != nil {
		t.Fatalf("StatsAnalyticsDimensionsGetForRange: %v", err)
	}
	if len(dims.ExtraDimensions["tenant_tier"]) != 2 || dims.ExtraDimensions["tenant_tier"][1] != "pro" {
		t.Fatalf("expected extra_dimensions tenant_tier, got %#v", dims.ExtraDimensions)
	}

	// 2. Perform sanitized mutations across channel, group, apikey, model, setting.
	ch := &model.Channel{
		Name:           "evt-ch",
		Type:           "openai/chat_completions",
		Enabled:        true,
		RateMultiplier: 1,
		Keys:           []model.ChannelKey{{Enabled: true, ChannelKey: "sk-channel-secret-999"}},
		CustomHeader:   []model.CustomHeader{{HeaderKey: "X-Secret", HeaderValue: "header-secret-999"}},
	}
	if err := ChannelCreate(ch, ctx); err != nil {
		t.Fatalf("ChannelCreate: %v", err)
	}
	newName := "evt-ch-updated"
	if _, err := ChannelUpdate(&model.ChannelUpdateRequest{ID: ch.ID, Name: &newName}, ctx); err != nil {
		t.Fatalf("ChannelUpdate: %v", err)
	}
	if err := ChannelEnabled(ch.ID, false, ctx); err != nil {
		t.Fatalf("ChannelEnabled: %v", err)
	}
	if err := ChannelDel(ch.ID, ctx); err != nil {
		t.Fatalf("ChannelDel: %v", err)
	}

	grp := &model.Group{Name: "evt-grp", Mode: model.GroupModeRoundRobin}
	if err := GroupCreate(grp, ctx); err != nil {
		t.Fatalf("GroupCreate: %v", err)
	}
	if err := GroupDel(grp.ID, ctx); err != nil {
		t.Fatalf("GroupDel: %v", err)
	}

	ak := &model.APIKey{Name: "evt-ak", APIKey: "sk-api-secret-999", Enabled: true}
	if err := APIKeyCreate(ak, ctx); err != nil {
		t.Fatalf("APIKeyCreate: %v", err)
	}
	if err := APIKeyDelete(ak.ID, ctx); err != nil {
		t.Fatalf("APIKeyDelete: %v", err)
	}

	if err := LLMCreate(model.LLMInfo{Name: "evt-model"}, ctx); err != nil {
		t.Fatalf("LLMCreate: %v", err)
	}
	if err := LLMDelete("evt-model", ctx); err != nil {
		t.Fatalf("LLMDelete: %v", err)
	}

	if err := SettingSetString(model.SettingKeyDebugMode, "true"); err != nil {
		t.Fatalf("SettingSetString: %v", err)
	}

	// Wait for async event bus & async notify.dispatch to finish.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st := mgr.EventBusStats()
		if st.Processed >= 11 {
			var kvNotes model.ExtensionKV
			if err := db.GetDB().Where("extension_id = ? AND kv_key = ?", "evt-prov-ext", "notifications").First(&kvNotes).Error; err == nil {
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}

	var kvEvents model.ExtensionKV
	if err := db.GetDB().Where("extension_id = ? AND kv_key = ?", "evt-prov-ext", "events").First(&kvEvents).Error; err != nil {
		t.Fatalf("expected recorded events in extension_kv: %v", err)
	}
	if strings.Contains(kvEvents.ValueJSON, "sk-channel-secret-999") ||
		strings.Contains(kvEvents.ValueJSON, "header-secret-999") ||
		strings.Contains(kvEvents.ValueJSON, "sk-api-secret-999") {
		t.Fatalf("sensitive credentials leaked into event payload: %s", kvEvents.ValueJSON)
	}
	var recorded []struct {
		Event   string         `json:"event"`
		Payload map[string]any `json:"payload"`
	}
	if err := json.Unmarshal([]byte(kvEvents.ValueJSON), &recorded); err != nil {
		t.Fatalf("unmarshal events kv: %v", err)
	}
	seen := make(map[string]bool)
	for _, ev := range recorded {
		seen[ev.Event] = true
	}
	for _, wantEvent := range []string{
		extension.EventChannelCreated,
		extension.EventChannelUpdated,
		extension.EventChannelEnabled,
		extension.EventChannelDeleted,
		extension.EventGroupCreated,
		extension.EventGroupDeleted,
		extension.EventAPIKeyCreated,
		extension.EventAPIKeyDeleted,
		extension.EventModelUpdated,
		extension.EventModelDeleted,
		extension.EventSettingUpdated,
	} {
		if !seen[wantEvent] {
			t.Fatalf("missing expected domain event %q in %v", wantEvent, seen)
		}
	}

	var kvNotes model.ExtensionKV
	if err := db.GetDB().Where("extension_id = ? AND kv_key = ?", "evt-prov-ext", "notifications").First(&kvNotes).Error; err != nil {
		t.Fatalf("expected recorded notify.dispatch in extension_kv: %v", err)
	}
	if !strings.Contains(kvNotes.ValueJSON, "channel.disabled") {
		t.Fatalf("expected channel.disabled notification, got %s", kvNotes.ValueJSON)
	}

	var errAudits []model.ExtensionAudit
	if err := db.GetDB().Where("extension_id = ? AND reason = ?", "evt-prov-ext", "event_error").Find(&errAudits).Error; err != nil {
		t.Fatalf("query event_error audits: %v", err)
	}
	if len(errAudits) > 0 {
		t.Fatalf("unexpected event_error audits: %+v", errAudits)
	}
}

func TestPhaseBResourceIDReuseReloadsSnapshotAndInvalidatesOldBinding(t *testing.T) {
	if err := db.InitDB("sqlite", filepath.Join(t.TempDir(), "op_reuse_gen.db"), false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		channelCache.Clear()
		channelKeyCache.Clear()
		groupCache.Clear()
		groupMap.Clear()
		apiKeyCache.Clear()
		apiKeyIDMap.Clear()
		settingCache.Clear()
		_ = db.Close()
	})
	if err := InitCache(); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	pkgDir := filepath.Join(root, "reuse-guard", "1.0.0")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: reuse-guard
  name: Reuse Guard
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
  timeoutMs: 500
permissions:
  - route.filter
hooks:
  - beforeDispatch
`
	script := `
defineExtension({
  hooks: {
    beforeDispatch(ctx) {
      return ctx.skip("should_not_match_reused_id");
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

	mgr, err := extension.NewManager(context.Background(), extension.Options{Dir: root, DB: db.GetDB()})
	if err != nil {
		t.Fatal(err)
	}
	extension.SetDefaultManager(mgr)
	t.Cleanup(func() {
		mgr.Shutdown()
		extension.SetDefaultManager(nil)
	})

	installed, err := mgr.Install(context.Background(), extension.InstallInput{
		ID:                 "reuse-guard",
		Version:            "1.0.0",
		GrantedPermissions: []extension.Permission{extension.PermRouteFilter},
		Enable:             true,
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	// Channel ID reuse: ChannelDel(1) -> ChannelCreate(ID: 1) without manual mgr.Reload().
	ch1 := &model.Channel{ID: 1, Name: "ch-orig", Type: "openai/chat_completions", Enabled: true, RateMultiplier: 1}
	if err := ChannelCreate(ch1, ctx); err != nil {
		t.Fatalf("ChannelCreate ch1: %v", err)
	}
	chBinding, err := mgr.CreateBinding(ctx, &model.ExtensionBinding{
		ExtensionID: "reuse-guard",
		ScopeType:   "channel",
		ScopeID:     "1",
		Enabled:     true,
		Mode:        "enforce",
		OnMismatch:  "skip_candidate",
	}, installed.Revision)
	if err != nil {
		t.Fatalf("CreateBinding channel: %v", err)
	}
	if chBinding.ScopeGeneration != ch1.Generation {
		t.Fatalf("expected channel binding ScopeGeneration=%d, got %d", ch1.Generation, chBinding.ScopeGeneration)
	}
	if !mgr.Snapshot().HasCandidateWork(extension.BindingScope{ChannelID: 1}) {
		t.Fatal("expected initial channel binding to match ChannelID=1")
	}

	if err := ChannelDel(1, ctx); err != nil {
		t.Fatalf("ChannelDel(1): %v", err)
	}
	ch2 := &model.Channel{ID: 1, Name: "ch-reused", Type: "openai/chat_completions", Enabled: true, RateMultiplier: 1}
	if err := ChannelCreate(ch2, ctx); err != nil {
		t.Fatalf("ChannelCreate ch2: %v", err)
	}
	if ch2.Generation == ch1.Generation {
		t.Fatalf("expected new channel generation != old %d", ch1.Generation)
	}
	// Snapshot must immediately stop matching old channel binding without manual Reload().
	if mgr.Snapshot().HasCandidateWork(extension.BindingScope{ChannelID: 1}) {
		t.Fatal("stale channel binding must not match reused ChannelID=1 in live snapshot")
	}
	bindings, err := mgr.ListBindings(ctx, "reuse-guard")
	if err != nil {
		t.Fatalf("ListBindings: %v", err)
	}
	if len(bindings) != 1 || bindings[0].Status != "invalid" || bindings[0].StatusReason != "stale_resource_generation" {
		t.Fatalf("expected stale_resource_generation on channel binding, got %+v", bindings)
	}

	// Group ID reuse: GroupDel(1) -> GroupCreate(ID: 1) without manual mgr.Reload().
	grp1 := &model.Group{ID: 1, Name: "grp-orig", Mode: model.GroupModeRoundRobin}
	if err := GroupCreate(grp1, ctx); err != nil {
		t.Fatalf("GroupCreate grp1: %v", err)
	}
	grpBinding, err := mgr.CreateBinding(ctx, &model.ExtensionBinding{
		ExtensionID: "reuse-guard",
		ScopeType:   "group",
		ScopeID:     "1",
		Enabled:     true,
		Mode:        "enforce",
		OnMismatch:  "skip_candidate",
	}, installed.Revision)
	if err != nil {
		t.Fatalf("CreateBinding group: %v", err)
	}
	if grpBinding.ScopeGeneration != grp1.Generation {
		t.Fatalf("expected group binding ScopeGeneration=%d, got %d", grp1.Generation, grpBinding.ScopeGeneration)
	}
	if !mgr.Snapshot().HasCandidateWork(extension.BindingScope{GroupID: 1}) {
		t.Fatal("expected initial group binding to match GroupID=1")
	}
	if err := GroupDel(1, ctx); err != nil {
		t.Fatalf("GroupDel(1): %v", err)
	}
	grp2 := &model.Group{ID: 1, Name: "grp-reused", Mode: model.GroupModeRoundRobin}
	if err := GroupCreate(grp2, ctx); err != nil {
		t.Fatalf("GroupCreate grp2: %v", err)
	}
	if mgr.Snapshot().HasCandidateWork(extension.BindingScope{GroupID: 1}) {
		t.Fatal("stale group binding must not match reused GroupID=1 in live snapshot")
	}

	// APIKey ID reuse: APIKeyDelete(1) -> APIKeyCreate(ID: 1) without manual mgr.Reload().
	ak1 := &model.APIKey{ID: 1, Name: "ak-orig", APIKey: "sk-reuse-1", Enabled: true}
	if err := APIKeyCreate(ak1, ctx); err != nil {
		t.Fatalf("APIKeyCreate ak1: %v", err)
	}
	akBinding, err := mgr.CreateBinding(ctx, &model.ExtensionBinding{
		ExtensionID: "reuse-guard",
		ScopeType:   "api_key",
		ScopeID:     "1",
		Enabled:     true,
		Mode:        "enforce",
		OnMismatch:  "skip_candidate",
	}, installed.Revision)
	if err != nil {
		t.Fatalf("CreateBinding api_key: %v", err)
	}
	if akBinding.ScopeGeneration != ak1.Generation {
		t.Fatalf("expected api_key binding ScopeGeneration=%d, got %d", ak1.Generation, akBinding.ScopeGeneration)
	}
	if !mgr.Snapshot().HasCandidateWork(extension.BindingScope{APIKeyID: 1}) {
		t.Fatal("expected initial api_key binding to match APIKeyID=1")
	}
	if err := APIKeyDelete(1, ctx); err != nil {
		t.Fatalf("APIKeyDelete(1): %v", err)
	}
	ak2 := &model.APIKey{ID: 1, Name: "ak-reused", APIKey: "sk-reuse-2", Enabled: true}
	if err := APIKeyCreate(ak2, ctx); err != nil {
		t.Fatalf("APIKeyCreate ak2: %v", err)
	}
	if mgr.Snapshot().HasCandidateWork(extension.BindingScope{APIKeyID: 1}) {
		t.Fatal("stale api_key binding must not match reused APIKeyID=1 in live snapshot")
	}
}
