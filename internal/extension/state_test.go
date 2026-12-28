package extension

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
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

func TestQuotaExpiredChargedRecoveryAndLateSettlement(t *testing.T) {
	if err := db.InitDB("sqlite", filepath.Join(t.TempDir(), "recovery.db"), false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ctx := context.Background()
	store := NewStateStore(db.GetDB())
	now := time.Unix(1700000000, 0)
	store.nowFunc = func() time.Time { return now }
	cases := []struct {
		id        string
		initial   QuotaStatus
		ttl       int
		want      QuotaStatus
		charged   int64
		reserved  int64
		completed int64
	}{
		{"expired-reserved", QuotaReserved, 10, QuotaRolledBack, 0, 0, 0},
		{"expired-charged", QuotaCharged, 10, QuotaUnknown, 1, 0, 0},
		{"expired-late-failure", QuotaCharged, 10, QuotaUnknown, 1, 0, 0},
		{"completed", QuotaCompleted, 10, QuotaCompleted, 1, 0, 1},
		{"failed", QuotaFailed, 10, QuotaFailed, 1, 0, 0},
		{"unknown", QuotaUnknown, 10, QuotaUnknown, 1, 0, 0},
		{"rolled-back", QuotaRolledBack, 10, QuotaRolledBack, 0, 0, 0},
		{"active-charged", QuotaCharged, 30, QuotaCharged, 1, 0, 0},
		{"active-reserved", QuotaReserved, 30, QuotaReserved, 0, 1, 0},
	}
	for _, tc := range cases {
		lease, allowed, err := store.ReserveQuota(ctx, ReserveQuotaInput{
			ExtensionID: "guard", QuotaScopeID: "pool", SessionRef: tc.id,
			MaxCalls: 1, LeaseTTLSeconds: tc.ttl, DispatchID: tc.id,
		})
		if err != nil || !allowed {
			t.Fatalf("%s reserve: allowed=%v err=%v", tc.id, allowed, err)
		}
		switch tc.initial {
		case QuotaReserved:
		case QuotaRolledBack:
			if rolled, err := store.RollbackQuota(ctx, lease.DispatchID); err != nil || !rolled {
				t.Fatalf("%s rollback: rolled=%v err=%v", tc.id, rolled, err)
			}
		default:
			if charged, err := store.ChargeQuota(ctx, lease.DispatchID); err != nil || !charged {
				t.Fatalf("%s charge: charged=%v err=%v", tc.id, charged, err)
			}
			if tc.initial != QuotaCharged {
				if err := store.SettleQuota(ctx, lease.DispatchID, tc.initial); err != nil {
					t.Fatalf("%s settle: %v", tc.id, err)
				}
			}
		}
	}

	now = now.Add(20 * time.Second)
	recoveryStore := NewStateStore(db.GetDB())
	recoveryStore.nowFunc = func() time.Time { return now }
	if processed, err := recoveryStore.ReclaimExpiredLeases(ctx); err != nil || processed != 3 {
		t.Fatalf("recover: processed=%d err=%v", processed, err)
	}
	for _, tc := range cases {
		var row model.ExtensionQuotaReservation
		if err := db.GetDB().Where("dispatch_id = ?", tc.id).First(&row).Error; err != nil {
			t.Fatal(err)
		}
		if row.Status != string(tc.want) {
			t.Errorf("%s status=%s, want %s", tc.id, row.Status, tc.want)
		}
		var state model.ExtensionSessionState
		if err := db.GetDB().Where("session_ref = ?", tc.id).First(&state).Error; err != nil {
			t.Fatal(err)
		}
		if state.ChargedCalls != tc.charged || state.ReservedCalls != tc.reserved || state.CompletedCalls != tc.completed {
			t.Errorf("%s counters=%+v", tc.id, state)
		}
	}
	if processed, err := recoveryStore.ReclaimExpiredLeases(ctx); err != nil || processed != 0 {
		t.Fatalf("repeat recovery: processed=%d err=%v", processed, err)
	}
	if rolled, err := store.RollbackQuota(ctx, "expired-charged"); err != nil || rolled {
		t.Fatalf("recovered charge must not refund: rolled=%v err=%v", rolled, err)
	}
	if _, allowed, err := store.ReserveQuota(ctx, ReserveQuotaInput{
		ExtensionID: "guard", QuotaScopeID: "pool", SessionRef: "expired-charged", MaxCalls: 1,
	}); err != nil || allowed {
		t.Fatalf("recovered charge must consume quota: allowed=%v err=%v", allowed, err)
	}

	// 长请求可能在租约到期后返回：已知结果可修正 unknown，重复结算不重复累计。
	for _, status := range []QuotaStatus{QuotaCompleted, QuotaCompleted, QuotaUnknown, QuotaFailed} {
		if err := store.SettleQuota(ctx, "expired-charged", status); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SettleQuota(ctx, "expired-late-failure", QuotaFailed); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id        string
		status    QuotaStatus
		completed int64
	}{
		{"expired-charged", QuotaCompleted, 1},
		{"expired-late-failure", QuotaFailed, 0},
	} {
		var row model.ExtensionQuotaReservation
		if err := db.GetDB().Where("dispatch_id = ?", tc.id).First(&row).Error; err != nil {
			t.Fatal(err)
		}
		var state model.ExtensionSessionState
		if err := db.GetDB().Where("session_ref = ?", tc.id).First(&state).Error; err != nil {
			t.Fatal(err)
		}
		if row.Status != string(tc.status) || state.ChargedCalls != 1 || state.ReservedCalls != 0 || state.CompletedCalls != tc.completed {
			t.Errorf("%s late settlement: status=%s counters=%+v", tc.id, row.Status, state)
		}
	}
}

func TestQuotaAcrossProcesses(t *testing.T) {
	const env = "OCTOPUS_TEST_SHARED_QUOTA_DB"
	path := os.Getenv(env)
	child := path != ""
	if !child {
		path = filepath.Join(t.TempDir(), "shared.db")
	}
	if err := db.InitDB("sqlite", path, false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	store := NewStateStore(db.GetDB())
	compete := func() int {
		wins := 0
		for i := range 8 {
			lease, ok, err := store.ReserveQuota(ctx, ReserveQuotaInput{ExtensionID: "guard", QuotaScopeID: "pool", SessionRef: "shared", MaxCalls: 3, DispatchID: fmt.Sprintf("%t-%d", child, i)})
			if err != nil {
				t.Fatal(err)
			}
			if !ok {
				continue
			}
			if charged, err := store.ChargeQuota(ctx, lease.DispatchID); err != nil || !charged {
				t.Fatalf("charge=%v err=%v", charged, err)
			}
			if err := store.SettleQuota(ctx, lease.DispatchID, QuotaCompleted); err != nil {
				t.Fatal(err)
			}
			wins++
		}
		return wins
	}
	if child {
		fmt.Println("ready")
		var signal string
		if _, err := fmt.Fscanln(os.Stdin, &signal); err != nil || signal != "go" {
			t.Fatal("missing start signal")
		}
		fmt.Println(compete())
		return
	}
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestQuotaAcrossProcesses$")
	cmd.Env = append(os.Environ(), env+"="+path)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			cancel()
			_ = cmd.Wait()
		}
	}()
	reader := bufio.NewReader(stdout)
	var status string
	if _, err := fmt.Fscanln(reader, &status); err != nil || status != "ready" {
		t.Fatalf("child readiness: %q, %v", status, err)
	}
	if _, err := fmt.Fprintln(stdin, "go"); err != nil {
		t.Fatal(err)
	}
	_ = stdin.Close()
	wins := compete()
	var other int
	if _, err := fmt.Fscanln(reader, &other); err != nil {
		t.Fatalf("child result: %v", err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	var state model.ExtensionSessionState
	if err := db.GetDB().Where("session_ref = ?", "shared").First(&state).Error; err != nil {
		t.Fatal(err)
	}
	if wins+other != 3 || state.ChargedCalls != 3 || state.CompletedCalls != 3 || state.ReservedCalls != 0 {
		t.Fatalf("wins=%d+%d ledger=%+v", wins, other, state)
	}
}

func TestManagerStartupRecoversExpiredQuotaAfterCrash(t *testing.T) {
	const childDBEnv = "OCTOPUS_QUOTA_CRASH_TEST_DB"
	if dbPath := os.Getenv(childDBEnv); dbPath != "" {
		if err := db.InitDB("sqlite", dbPath, false); err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		store := NewStateStore(db.GetDB())
		for _, id := range []string{"expired-reserved", "expired-charged", "active-charged"} {
			lease, allowed, err := store.ReserveQuota(ctx, ReserveQuotaInput{
				ExtensionID: "guard", QuotaScopeID: "pool", SessionRef: id, MaxCalls: 1, DispatchID: id,
			})
			if err != nil || !allowed {
				t.Fatalf("%s reserve: allowed=%v err=%v", id, allowed, err)
			}
			if id != "expired-reserved" {
				if charged, err := store.ChargeQuota(ctx, lease.DispatchID); err != nil || !charged {
					t.Fatalf("%s charge: charged=%v err=%v", id, charged, err)
				}
			}
			if id != "active-charged" {
				if err := db.GetDB().Model(&model.ExtensionQuotaReservation{}).
					Where("dispatch_id = ?", id).Update("lease_expires_at", time.Now().Unix()-1).Error; err != nil {
					t.Fatal(err)
				}
			}
		}
		fmt.Println("quota-crash-ready")
		// 保持 DB 打开，等待父进程强制终止；不运行关闭或结算清理。
		time.Sleep(time.Hour)
		t.Fatal("crash helper was not terminated")
	}

	dbPath := filepath.Join(t.TempDir(), "restart.db")
	childCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	child := exec.CommandContext(childCtx, os.Args[0], "-test.run=^TestManagerStartupRecoversExpiredQuotaAfterCrash$", "-test.v")
	child.Env = append(os.Environ(), childDBEnv+"="+dbPath)
	stdout, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = child.Process.Kill()
		_ = child.Wait()
	}()
	scanner := bufio.NewScanner(stdout)
	ready := false
	for scanner.Scan() {
		if scanner.Text() == "quota-crash-ready" {
			ready = true
			break
		}
	}
	if !ready {
		t.Fatalf("crash helper did not reach charge boundary: scan=%v context=%v", scanner.Err(), childCtx.Err())
	}
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := child.Wait(); err == nil {
		t.Fatal("crash helper unexpectedly exited cleanly")
	}
	if err := db.InitDB("sqlite", dbPath, false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	manager, err := NewManager(context.Background(), Options{DB: db.GetDB(), Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(manager.Shutdown)
	for id, want := range map[string]QuotaStatus{
		"expired-reserved": QuotaRolledBack,
		"expired-charged":  QuotaUnknown,
		"active-charged":   QuotaCharged,
	} {
		var row model.ExtensionQuotaReservation
		if err := db.GetDB().Where("dispatch_id = ?", id).First(&row).Error; err != nil {
			t.Fatal(err)
		}
		if row.Status != string(want) {
			t.Errorf("%s startup status=%s, want %s", id, row.Status, want)
		}
	}
	var state model.ExtensionSessionState
	if err := db.GetDB().Where("session_ref = ?", "expired-charged").First(&state).Error; err != nil {
		t.Fatal(err)
	}
	if state.ChargedCalls != 1 || state.ReservedCalls != 0 || state.CompletedCalls != 0 {
		t.Fatalf("startup recovery must retain charge: %+v", state)
	}
}
