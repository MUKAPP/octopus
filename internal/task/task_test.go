package task

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestDynamicTaskLifecycleAndNonReentrant(t *testing.T) {
	StartBackground()

	name := "ext:test-lifecycle:tick"
	defer Remove(name)

	var active atomic.Int32
	var maxActive atomic.Int32
	var calls atomic.Int32
	release := make(chan struct{})

	UpsertDynamic(name, 20*time.Millisecond, true, func() {
		calls.Add(1)
		cur := active.Add(1)
		for {
			prev := maxActive.Load()
			if cur <= prev || maxActive.CompareAndSwap(prev, cur) {
				break
			}
		}
		<-release
		active.Add(-1)
	})

	if !HasTask(name) {
		t.Fatalf("expected task %s to be registered", name)
	}

	time.Sleep(80 * time.Millisecond)
	if got := maxActive.Load(); got != 1 {
		close(release)
		t.Fatalf("expected non-reentrant maxActive=1, got %d", got)
	}
	close(release)

	var replacedCalls atomic.Int32
	UpsertDynamic(name, 25*time.Millisecond, true, func() {
		replacedCalls.Add(1)
	})
	time.Sleep(90 * time.Millisecond)
	if replacedCalls.Load() == 0 {
		t.Fatalf("expected replaced task to fire")
	}

	Remove(name)
	if HasTask(name) {
		t.Fatalf("expected task %s to be removed", name)
	}
	afterRemove := replacedCalls.Load()
	time.Sleep(80 * time.Millisecond)
	if got := replacedCalls.Load(); got != afterRemove {
		t.Fatalf("expected removed task to stop firing, before=%d after=%d", afterRemove, got)
	}
}
