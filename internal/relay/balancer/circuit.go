package balancer

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/op"
	"github.com/bestruirui/octopus/internal/utils/log"
)

// CircuitState 熔断器状态
type CircuitState int

const (
	StateClosed   CircuitState = iota // 正常通行
	StateOpen                         // 熔断中，拒绝所有请求
	StateHalfOpen                     // 半开，仅允许单个试探请求
)

// circuitEntry 单个熔断器条目
type circuitEntry struct {
	State               CircuitState
	ConsecutiveFailures int64
	LastFailureTime     time.Time
	TripCount           int // 累计熔断触发次数（用于指数退避）
	mu                  sync.Mutex
}

// 全局熔断器存储
var globalBreaker sync.Map // key: string -> value: *circuitEntry

// circuitKey 生成熔断器键：channelID:channelKeyID:modelName
func circuitKey(channelID, keyID int, modelName string) string {
	return fmt.Sprintf("%d:%d:%s", channelID, keyID, modelName)
}

// getOrCreateEntry 获取或创建熔断器条目
func getOrCreateEntry(key string) *circuitEntry {
	if v, ok := globalBreaker.Load(key); ok {
		return v.(*circuitEntry)
	}
	entry := &circuitEntry{State: StateClosed}
	actual, _ := globalBreaker.LoadOrStore(key, entry)
	return actual.(*circuitEntry)
}

// isCircuitBreakerEnabled 返回熔断器是否启用；配置缺失或非法时保持既有启用行为。
func isCircuitBreakerEnabled() bool {
	enabled, err := op.SettingGetBool(model.SettingKeyCircuitBreakerEnabled)
	return err != nil || enabled
}

// getThreshold 获取熔断阈值配置
func getThreshold() int64 {
	v, err := op.SettingGetInt(model.SettingKeyCircuitBreakerThreshold)
	if err != nil || v <= 0 {
		return 5
	}
	return int64(v)
}

// GetCooldown 获取当前冷却时间（带指数退避）
func GetCooldown(tripCount int) time.Duration {
	base, err := op.SettingGetInt(model.SettingKeyCircuitBreakerCooldown)
	if err != nil || base <= 0 {
		base = 60
	}
	maxCooldown, err := op.SettingGetInt(model.SettingKeyCircuitBreakerMaxCooldown)
	if err != nil || maxCooldown <= 0 {
		maxCooldown = 600
	}

	// 指数退避：baseCooldown * 2^(tripCount-1)
	cooldown := base
	if tripCount > 1 {
		shift := tripCount - 1
		if shift > 20 { // 防止溢出
			shift = 20
		}
		cooldown = base << shift
	}
	if cooldown > maxCooldown {
		cooldown = maxCooldown
	}

	return time.Duration(cooldown) * time.Second
}

// GetCircuitState 返回熔断器当前状态，但不会把 Open 转为 HalfOpen。
// remaining 仅在仍处于冷却期的 Open 状态下有意义。
func GetCircuitState(channelID, keyID int, modelName string) (state CircuitState, remaining time.Duration) {
	if !isCircuitBreakerEnabled() {
		globalBreaker.Clear()
		return StateClosed, 0
	}
	v, ok := globalBreaker.Load(circuitKey(channelID, keyID, modelName))
	if !ok {
		return StateClosed, 0
	}
	entry := v.(*circuitEntry)
	entry.mu.Lock()
	defer entry.mu.Unlock()

	if entry.State != StateOpen {
		return entry.State, 0
	}
	cooldown := GetCooldown(entry.TripCount)
	elapsed := time.Since(entry.LastFailureTime)
	if elapsed >= cooldown {
		return StateOpen, 0
	}
	return StateOpen, cooldown - elapsed
}

// IsTripped 检查通道是否处于熔断状态
// 返回 tripped=true 表示该通道应被跳过，remaining 为剩余冷却时间
func IsTripped(channelID, keyID int, modelName string) (tripped bool, remaining time.Duration) {
	tripped, remaining, _ = AcquireProbe(channelID, keyID, modelName)
	return tripped, remaining
}

// AcquireProbe 检查通道是否处于熔断状态；当冷却时间已过且从 Open 原子转为 HalfOpen 时返回 probeTaken=true。
func AcquireProbe(channelID, keyID int, modelName string) (tripped bool, remaining time.Duration, probeTaken bool) {
	if !isCircuitBreakerEnabled() {
		globalBreaker.Clear()
		return false, 0, false
	}

	key := circuitKey(channelID, keyID, modelName)
	v, ok := globalBreaker.Load(key)
	if !ok {
		return false, 0, false // 无记录，视为 Closed
	}
	entry := v.(*circuitEntry)

	entry.mu.Lock()
	defer entry.mu.Unlock()

	switch entry.State {
	case StateClosed:
		return false, 0, false

	case StateOpen:
		cooldown := GetCooldown(entry.TripCount)
		elapsed := time.Since(entry.LastFailureTime)
		if elapsed >= cooldown {
			entry.State = StateHalfOpen
			log.Infof("circuit breaker [%s] Open -> HalfOpen (cooldown %v elapsed)", key, cooldown)
			return false, 0, true
		}
		// 仍在冷却中
		return true, cooldown - elapsed, false

	case StateHalfOpen:
		// 已有试探请求在进行中，拒绝其他请求
		return true, 0, false

	default:
		return false, 0, false
	}
}

// ReleaseProbe 在取得 HalfOpen 探针但未实际发包即退出时，原子将其恢复为 Open，
// 不递增 TripCount 也不修改 LastFailureTime。
func ReleaseProbe(channelID, keyID int, modelName string) {
	v, ok := globalBreaker.Load(circuitKey(channelID, keyID, modelName))
	if !ok {
		return
	}
	entry := v.(*circuitEntry)
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if entry.State == StateHalfOpen {
		entry.State = StateOpen
	}
}

// ResetCircuit 在全部候选熔断时重新开放指定组合，保留已恢复 Closed 的新失败计数。
func ResetCircuit(ctx context.Context, channelID, keyID int, modelName string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	v, ok := globalBreaker.Load(circuitKey(channelID, keyID, modelName))
	if !ok {
		return nil
	}
	entry := v.(*circuitEntry)
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if entry.State != StateOpen && entry.State != StateHalfOpen {
		return nil
	}
	entry.State = StateClosed
	entry.ConsecutiveFailures = 0
	entry.LastFailureTime = time.Time{}
	entry.TripCount = 0
	return nil
}

// RecordSuccess 记录成功，重置熔断器状态
func RecordSuccess(channelID, keyID int, modelName string) {
	if !isCircuitBreakerEnabled() {
		globalBreaker.Clear()
		return
	}

	key := circuitKey(channelID, keyID, modelName)
	v, ok := globalBreaker.Load(key)
	if !ok {
		return
	}
	entry := v.(*circuitEntry)

	entry.mu.Lock()
	defer entry.mu.Unlock()

	if entry.State == StateHalfOpen {
		log.Infof("circuit breaker [%s] HalfOpen -> Closed (probe succeeded)", key)
	}

	// 重置全部状态
	entry.State = StateClosed
	entry.ConsecutiveFailures = 0
	entry.TripCount = 0
}

// Probe 将熔断器转为半开，仅允许一个请求试探。
// 熔断器关闭时不清理已有状态，也不取得探针。
func Probe(channelID, keyID int, modelName string) bool {
	if !isCircuitBreakerEnabled() {
		return false
	}
	v, ok := globalBreaker.Load(circuitKey(channelID, keyID, modelName))
	if !ok {
		return false
	}
	entry := v.(*circuitEntry)
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if entry.State != StateOpen {
		return false
	}
	entry.State = StateHalfOpen
	return true
}

// RecordFailure 记录失败，可能触发熔断
func RecordFailure(channelID, keyID int, modelName string) {
	if !isCircuitBreakerEnabled() {
		globalBreaker.Clear()
		return
	}

	key := circuitKey(channelID, keyID, modelName)
	entry := getOrCreateEntry(key)

	entry.mu.Lock()
	defer entry.mu.Unlock()

	entry.LastFailureTime = time.Now()

	switch entry.State {
	case StateClosed:
		entry.ConsecutiveFailures++
		threshold := getThreshold()
		if entry.ConsecutiveFailures >= threshold {
			entry.State = StateOpen
			entry.TripCount++
			log.Warnf("circuit breaker [%s] Closed -> Open (failures=%d >= threshold=%d, tripCount=%d, cooldown=%v)",
				key, entry.ConsecutiveFailures, threshold, entry.TripCount, GetCooldown(entry.TripCount))
		}

	case StateHalfOpen:
		// 试探失败，重新进入 Open 状态，TripCount 递增（冷却时间翻倍）
		entry.State = StateOpen
		entry.TripCount++
		entry.ConsecutiveFailures = 0 // 重新开始计数
		log.Warnf("circuit breaker [%s] HalfOpen -> Open (probe failed, tripCount=%d, cooldown=%v)",
			key, entry.TripCount, GetCooldown(entry.TripCount))

	case StateOpen:
		// 理论上不应该在 Open 状态下接收到失败记录（请求应被拒绝），
		// 但为安全起见仍更新失败时间
	}
}
