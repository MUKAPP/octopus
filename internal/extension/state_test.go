package extension

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bestruirui/octopus/internal/db"
	"github.com/bestruirui/octopus/internal/model"
)

func TestQuotaLedgerBoundariesAndConcurrency(t *testing.T) {
	if err := db.InitDB("sqlite", filepath.Join(t.TempDir(), "quota.db"), false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	store := NewStateStore(db.GetDB())
	ctx := context.Background()
	sessionRef := ComputeSessionRef("guard", "upstreamAccount:pool-a", "raw-session-1")
	if sessionRef == "raw-session-1" {
		t.Fatal("sessionRef must not store plaintext session id")
	}

	// 预留并扣减前 99 次。
	for i := range 99 {
		lease, ok, err := store.ReserveQuota(ctx, ReserveQuotaInput{
			ExtensionID:  "guard",
			QuotaScopeID: "upstreamAccount:pool-a",
			SessionRef:   sessionRef,
			MaxCalls:     100,
			DispatchID:   fmt.Sprintf("d-%d", i),
		})
		if err != nil || !ok {
			t.Fatalf("call %d reserve failed: ok=%v err=%v", i+1, ok, err)
		}
		charged, err := store.ChargeQuota(ctx, lease.DispatchID)
		if err != nil || !charged {
			t.Fatalf("call %d charge failed: charged=%v err=%v", i+1, charged, err)
		}
		status := QuotaCompleted
		if i%2 == 1 {
			status = QuotaFailed // 失败调用仍计入已消耗次数。
		}
		if err := store.SettleQuota(ctx, lease.DispatchID, status); err != nil {
			t.Fatalf("call %d settle failed: %v", i+1, err)
		}
	}

	// 20 个并发请求竞争最后一个名额（第 100 次），只能有一个成功。
	var winners atomic.Int32
	var winningID atomic.Value
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			lease, ok, err := store.ReserveQuota(ctx, ReserveQuotaInput{
				ExtensionID:  "guard",
				QuotaScopeID: "upstreamAccount:pool-a",
				SessionRef:   sessionRef,
				MaxCalls:     100,
				DispatchID:   fmt.Sprintf("race-%d", idx),
			})
			if err != nil {
				t.Errorf("concurrent reserve error: %v", err)
				return
			}
			if ok {
				winners.Add(1)
				winningID.Store(lease.DispatchID)
			}
		}(i)
	}
	wg.Wait()
	if winners.Load() != 1 {
		t.Fatalf("expected exactly 1 winner for 100th slot, got %d", winners.Load())
	}

	// 胜者未发送时回滚应释放第 100 个名额；随后重新预留并扣额后第 101 次必被拒绝。
	winID := winningID.Load().(string)
	if rolled, err := store.RollbackQuota(ctx, winID); err != nil || !rolled {
		t.Fatalf("rollback failed: rolled=%v err=%v", rolled, err)
	}
	lease100, ok, err := store.ReserveQuota(ctx, ReserveQuotaInput{
		ExtensionID:  "guard",
		QuotaScopeID: "upstreamAccount:pool-a",
		SessionRef:   sessionRef,
		MaxCalls:     100,
		DispatchID:   "d-100",
	})
	if err != nil || !ok {
		t.Fatalf("100th reserve after rollback failed: ok=%v err=%v", ok, err)
	}
	if charged, err := store.ChargeQuota(ctx, lease100.DispatchID); err != nil || !charged {
		t.Fatalf("100th charge failed: charged=%v err=%v", charged, err)
	}
	// 已 charged 后禁止回滚退费。
	if rolled, err := store.RollbackQuota(ctx, lease100.DispatchID); err != nil || rolled {
		t.Fatalf("charged lease must not roll back: rolled=%v err=%v", rolled, err)
	}

	if _, ok, err := store.ReserveQuota(ctx, ReserveQuotaInput{
		ExtensionID:  "guard",
		QuotaScopeID: "upstreamAccount:pool-a",
		SessionRef:   sessionRef,
		MaxCalls:     100,
		DispatchID:   "d-101",
	}); err != nil || ok {
		t.Fatalf("101st reserve must be rejected: ok=%v err=%v", ok, err)
	}

	var st model.ExtensionSessionState
	if err := db.GetDB().Where("session_ref = ?", sessionRef).First(&st).Error; err != nil {
		t.Fatal(err)
	}
	if st.ChargedCalls != 100 || st.ReservedCalls != 0 {
		t.Fatalf("unexpected ledger state: %+v", st)
	}
}

func TestQuotaExpiredLeaseReclaimRacesSafelyWithCharge(t *testing.T) {
	if err := db.InitDB("sqlite", filepath.Join(t.TempDir(), "lease.db"), false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	store := NewStateStore(db.GetDB())
	now := time.Unix(1700000000, 0)
	store.nowFunc = func() time.Time { return now }
	ctx := context.Background()
	sessionRef := ComputeSessionRef("guard", "upstreamAccount:pool-b", "sess-lease")

	lease, ok, err := store.ReserveQuota(ctx, ReserveQuotaInput{
		ExtensionID:     "guard",
		QuotaScopeID:    "upstreamAccount:pool-b",
		SessionRef:      sessionRef,
		MaxCalls:        1,
		LeaseTTLSeconds: 10,
		DispatchID:      "expiring-1",
	})
	if err != nil || !ok {
		t.Fatalf("reserve failed: ok=%v err=%v", ok, err)
	}

	// 推进时钟超过租约 TTL 后，ChargeQuota 必须拒绝发包，回收任务可安全释放。
	now = now.Add(20 * time.Second)
	charged, err := store.ChargeQuota(ctx, lease.DispatchID)
	if err != nil || charged {
		t.Fatalf("expired lease must not be charged: charged=%v err=%v", charged, err)
	}
	reclaimed, err := store.ReclaimExpiredLeases(ctx)
	if err != nil || reclaimed != 1 {
		t.Fatalf("expected 1 reclaimed lease, got reclaimed=%d err=%v", reclaimed, err)
	}
	// 回收后新请求可重新拿到唯一名额。
	if _, ok, err := store.ReserveQuota(ctx, ReserveQuotaInput{
		ExtensionID:  "guard",
		QuotaScopeID: "upstreamAccount:pool-b",
		SessionRef:   sessionRef,
		MaxCalls:     1,
		DispatchID:   "fresh-1",
	}); err != nil || !ok {
		t.Fatalf("fresh reserve after reclaim failed: ok=%v err=%v", ok, err)
	}
}
