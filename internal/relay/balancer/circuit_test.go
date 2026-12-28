package balancer

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/bestruirui/octopus/internal/db"
	"github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/op"
)

func initCircuitTestDB(t *testing.T) {
	t.Helper()
	if err := db.InitDB("sqlite", filepath.Join(t.TempDir(), "circuit.db"), false); err != nil {
		t.Fatalf("初始化测试数据库失败：%v", err)
	}
	if err := op.InitCache(); err != nil {
		t.Fatalf("初始化测试缓存失败：%v", err)
	}
	globalBreaker.Clear()
	t.Cleanup(func() {
		globalBreaker.Clear()
		_ = db.Close()
	})
}

func TestCircuitBreakerDisabledBypassesAndClearsState(t *testing.T) {
	initCircuitTestDB(t)
	const channelID, keyID = 1, 1
	const modelName = "test-model"

	if err := op.SettingSetString(model.SettingKeyCircuitBreakerEnabled, "false"); err != nil {
		t.Fatalf("关闭熔断器失败：%v", err)
	}
	for range 4 {
		RecordFailure(channelID, keyID, modelName)
	}

	if err := op.SettingSetString(model.SettingKeyCircuitBreakerEnabled, "true"); err != nil {
		t.Fatalf("启用熔断器失败：%v", err)
	}
	RecordFailure(channelID, keyID, modelName)
	if tripped, _ := IsTripped(channelID, keyID, modelName); tripped {
		t.Fatal("关闭期间的失败不应在重新启用后触发熔断")
	}

	for range 4 {
		RecordFailure(channelID, keyID, modelName)
	}
	if tripped, _ := IsTripped(channelID, keyID, modelName); !tripped {
		t.Fatal("启用后的连续失败应触发熔断")
	}

	if err := op.SettingSetString(model.SettingKeyCircuitBreakerEnabled, "false"); err != nil {
		t.Fatalf("再次关闭熔断器失败：%v", err)
	}
	if tripped, _ := IsTripped(channelID, keyID, modelName); tripped {
		t.Fatal("关闭熔断器后不应跳过请求")
	}

	if err := op.SettingSetString(model.SettingKeyCircuitBreakerEnabled, "true"); err != nil {
		t.Fatalf("再次启用熔断器失败：%v", err)
	}
	if tripped, _ := IsTripped(channelID, keyID, modelName); tripped {
		t.Fatal("关闭熔断器应清除已有熔断状态")
	}
}

func TestAcquireProbeAndReleaseProbe(t *testing.T) {
	initCircuitTestDB(t)
	const channelID, keyID = 7, 11
	const modelName = "probe-model"

	// Closed state does not take a probe.
	if tripped, _, probeTaken := AcquireProbe(channelID, keyID, modelName); tripped || probeTaken {
		t.Fatalf("expected (false, false) on closed state, got tripped=%v probeTaken=%v", tripped, probeTaken)
	}

	// Trip the circuit to Open.
	for range 5 {
		RecordFailure(channelID, keyID, modelName)
	}
	v, ok := globalBreaker.Load(circuitKey(channelID, keyID, modelName))
	if !ok {
		t.Fatal("expected circuit entry to exist")
	}
	entry := v.(*circuitEntry)

	// Still in cooldown: tripped=true, probeTaken=false.
	if tripped, remaining, probeTaken := AcquireProbe(channelID, keyID, modelName); !tripped || remaining <= 0 || probeTaken {
		t.Fatalf("expected tripped during cooldown without probe, got tripped=%v remaining=%v probeTaken=%v", tripped, remaining, probeTaken)
	}

	// Expire cooldown cleanly without sleeping.
	pastFailure := time.Now().Add(-2 * time.Minute)
	entry.mu.Lock()
	entry.LastFailureTime = pastFailure
	tripCountBefore := entry.TripCount
	entry.mu.Unlock()

	// AcquireProbe transitions Open -> HalfOpen and reports probeTaken=true.
	if tripped, _, probeTaken := AcquireProbe(channelID, keyID, modelName); tripped || !probeTaken {
		t.Fatalf("expected probe acquired after cooldown, got tripped=%v probeTaken=%v", tripped, probeTaken)
	}
	if state, _ := GetCircuitState(channelID, keyID, modelName); state != StateHalfOpen {
		t.Fatalf("expected StateHalfOpen, got %v", state)
	}

	// Second caller sees HalfOpen and is blocked without taking a probe.
	if tripped, _, probeTaken := AcquireProbe(channelID, keyID, modelName); !tripped || probeTaken {
		t.Fatalf("expected second caller blocked on HalfOpen, got tripped=%v probeTaken=%v", tripped, probeTaken)
	}

	// ReleaseProbe restores Open without bumping TripCount or LastFailureTime.
	ReleaseProbe(channelID, keyID, modelName)
	if state, _ := GetCircuitState(channelID, keyID, modelName); state != StateOpen {
		t.Fatalf("expected StateOpen after ReleaseProbe, got %v", state)
	}
	entry.mu.Lock()
	if entry.TripCount != tripCountBefore || !entry.LastFailureTime.Equal(pastFailure) {
		entry.mu.Unlock()
		t.Fatalf("ReleaseProbe modified TripCount/LastFailureTime: got tripCount=%d (want %d), lastFailure=%v (want %v)",
			entry.TripCount, tripCountBefore, entry.LastFailureTime, pastFailure)
	}
	entry.mu.Unlock()

	// Releasing on StateOpen is a safe no-op; subsequent AcquireProbe can take the probe again.
	ReleaseProbe(channelID, keyID, modelName)
	if tripped, _, probeTaken := AcquireProbe(channelID, keyID, modelName); tripped || !probeTaken {
		t.Fatalf("expected probe available again after ReleaseProbe, got tripped=%v probeTaken=%v", tripped, probeTaken)
	}

	// RecordSuccess closes the circuit; ReleaseProbe on Closed is a no-op.
	RecordSuccess(channelID, keyID, modelName)
	ReleaseProbe(channelID, keyID, modelName)
	if state, _ := GetCircuitState(channelID, keyID, modelName); state != StateClosed {
		t.Fatalf("expected StateClosed, got %v", state)
	}
}
