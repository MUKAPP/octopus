package extension

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/bestruirui/octopus/internal/db"
	"github.com/bestruirui/octopus/internal/model"
)

func TestDryRunIsolatedCompareAndNoSideEffects(t *testing.T) {
	if err := db.InitDB("sqlite", filepath.Join(t.TempDir(), "dryrun.db"), false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	root := t.TempDir()
	manifestV1 := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: sample-guard
  name: Sample Guard
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
permissions:
  - conversation.read.outbound
  - route.filter
  - state.kv.write
hooks:
  - beforeDispatch
`
	scriptV1 := `
defineExtension({
  hooks: {
    beforeDispatch(ctx) {
      if (ctx.state && ctx.state.put) { ctx.state.put('should_not_write', 1) }
      const s = ctx.outbound.conversation
      if (!s.available || s.assistantActionTurns < 2) {
        return ctx.skip('too_short', { actionTurns: s.assistantActionTurns || 0 })
      }
      return ctx.pass({ actionTurns: s.assistantActionTurns })
    }
  }
})
`
	manifestV2 := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: sample-guard
  name: Sample Guard
  version: 2.0.0
runtime:
  type: javascript
  entrypoint: main.js
permissions:
  - conversation.read.outbound
  - route.filter
hooks:
  - beforeDispatch
`
	scriptV2 := `
defineExtension({
  hooks: {
    beforeDispatch(ctx) {
      return ctx.pass({ v: 2 })
    }
  }
})
`
	writeTestPkg(t, root, "sample-guard", "1.0.0", manifestV1, scriptV1)
	writeTestPkg(t, root, "sample-guard", "2.0.0", manifestV2, scriptV2)

	mgr, err := NewManager(context.Background(), Options{Dir: root, DB: db.GetDB()})
	if err != nil {
		t.Fatal(err)
	}

	body := `{"input":[{"type":"message","role":"user","content":"u1"},{"type":"message","role":"assistant","content":"a1"}]}`
	res, err := mgr.DryRun(context.Background(), DryRunInput{
		ExtensionID:    "sample-guard",
		Version:        "1.0.0",
		CompareVersion: "2.0.0",
		Stage:          "beforeDispatch",
		Protocol:       "openai/responses",
		Body:           body,
	})
	if err != nil {
		t.Fatalf("DryRun failed: %v", err)
	}
	if !res.Analysis.Available || res.Analysis.AssistantActionTurns != 1 {
		t.Fatalf("unexpected analysis: %+v", res.Analysis)
	}
	if res.Decision == nil || res.Decision.Action != ActionSkipCandidate || res.Decision.Reason != "too_short" {
		t.Fatalf("unexpected v1 decision: %+v", res.Decision)
	}
	if res.QuotaStatus != "unknown_no_ledger_snapshot" {
		t.Fatalf("unexpected quota status without snapshot: %q", res.QuotaStatus)
	}
	if res.Compare == nil || res.Compare.Decision == nil || res.Compare.Decision.Action != ActionPass || len(res.CompareFieldDiff) == 0 {
		t.Fatalf("unexpected compare result: compare=%+v diff=%v", res.Compare, res.CompareFieldDiff)
	}

	// 确认离线试运行未向真实 KV 表写入任何记录。
	var kvCount int64
	if err := db.GetDB().Model(&model.ExtensionKV{}).Count(&kvCount).Error; err != nil {
		t.Fatal(err)
	}
	if kvCount != 0 {
		t.Fatalf("dry-run wrote %d KV rows, want 0", kvCount)
	}

	// 提供假设账本快照后应计算模拟配额状态。
	resQuota, err := mgr.DryRun(context.Background(), DryRunInput{
		ExtensionID:   "sample-guard",
		Version:       "2.0.0",
		Stage:         "beforeDispatch",
		Protocol:      "openai/responses",
		Headers:       map[string]string{"X-Octopus-Session-ID": "sess-dr-1"},
		Body:          body,
		QuotaSnapshot: &DryRunQuotaSnapshot{ChargedCalls: 99, ReservedCalls: 1, MaxCalls: 100},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resQuota.QuotaStatus != "limit_reached" {
		t.Fatalf("expected limit_reached, got %q", resQuota.QuotaStatus)
	}
}
