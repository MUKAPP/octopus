package extension

import (
	"maps"
	"math"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	metricsWindowSize      = 1024
	maxMetricsSeries       = 512
	maxCustomMetricsPerKey = 64
)

type metricsSeriesKey struct {
	ExtensionID string
	Hook        string
}

type hookMetricsSeries struct {
	totalCalls    int64
	errorCalls    int64
	samples       [metricsWindowSize]float64
	sampleCount   int
	sampleNext    int
	skipCounts    map[string]int64
	customMetrics map[string]float64
}

// HookMetricsSnapshot 描述单个 (extension_id, hook) 维度的指标快照。
type HookMetricsSnapshot struct {
	ExtensionID   string             `json:"extension_id"`
	Hook          string             `json:"hook"`
	TotalCalls    int64              `json:"total_calls"`
	ErrorCalls    int64              `json:"error_calls"`
	ErrorRate     float64            `json:"error_rate"`
	DurationMSP50 float64            `json:"duration_ms_p50"`
	DurationMSP95 float64            `json:"duration_ms_p95"`
	DurationMSP99 float64            `json:"duration_ms_p99"`
	SkipCounts    map[string]int64   `json:"skip_counts_by_reason,omitempty"`
	CustomMetrics map[string]float64 `json:"custom_metrics,omitempty"`
}

// RouteMetricsSnapshot 描述路由候选评估与耗尽率指标。
type RouteMetricsSnapshot struct {
	Evaluations   int64   `json:"evaluations"`
	Exhausted     int64   `json:"exhausted"`
	ExhaustedRate float64 `json:"exhausted_rate"`
}

// QuotaMetricsSnapshot 描述配额扣额、结算状态与判卷差异指标。
type QuotaMetricsSnapshot struct {
	ChargedCalls             int64 `json:"charged_calls"`
	CompletedCalls           int64 `json:"completed_calls"`
	FailedCalls              int64 `json:"failed_calls"`
	UnknownCalls             int64 `json:"unknown_calls"`
	UpstreamDiscrepancyCount int64 `json:"upstream_discrepancy_count"`
}

// ExtensionMetricsSnapshot 是 GET /api/v1/extensions/metrics 的完整响应结构。
type ExtensionMetricsSnapshot struct {
	CollectedAt int64                 `json:"collected_at"`
	Hooks       []HookMetricsSnapshot `json:"hooks"`
	Route       RouteMetricsSnapshot  `json:"route"`
	Quota       QuotaMetricsSnapshot  `json:"quota"`
	Events      EventBusStats         `json:"events"`
}

// MetricsCollector 线程安全地聚合扩展延迟分位数、异常率、跳过分布、路由耗尽率与配额差异。
type MetricsCollector struct {
	mu                       sync.Mutex
	hooks                    map[metricsSeriesKey]*hookMetricsSeries
	routeEvaluations         int64
	routeExhausted           int64
	quotaChargedCalls        int64
	quotaCompletedCalls      int64
	quotaFailedCalls         int64
	quotaUnknownCalls        int64
	quotaUpstreamDiscrepancy int64
}

// NewMetricsCollector 构造扩展指标采集器。
func NewMetricsCollector() *MetricsCollector {
	return &MetricsCollector{
		hooks: make(map[metricsSeriesKey]*hookMetricsSeries),
	}
}

// RecordHookExecution 记录单次扩展/策略 Hook 调用延迟、异常、跳过原因与自定义指标。
func (c *MetricsCollector) RecordHookExecution(
	extensionID string,
	hook Hook,
	duration time.Duration,
	action DecisionAction,
	reason string,
	err error,
	customMetrics map[string]float64,
) {
	if c == nil || strings.TrimSpace(extensionID) == "" {
		return
	}
	key := metricsSeriesKey{
		ExtensionID: extensionID,
		Hook:        string(hook),
	}
	ms := float64(duration.Microseconds()) / 1000.0
	if ms < 0 {
		ms = 0
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	series, ok := c.hooks[key]
	if !ok {
		if len(c.hooks) >= maxMetricsSeries {
			return
		}
		series = &hookMetricsSeries{
			skipCounts:    make(map[string]int64),
			customMetrics: make(map[string]float64),
		}
		c.hooks[key] = series
	}
	series.totalCalls++
	if err != nil {
		series.errorCalls++
	}
	series.samples[series.sampleNext] = ms
	series.sampleNext = (series.sampleNext + 1) % metricsWindowSize
	if series.sampleCount < metricsWindowSize {
		series.sampleCount++
	}
	if action == ActionSkipCandidate || action == ActionDeferCandidate || action == ActionRejectRequest || action == ActionStop {
		r := auditReason(reason)
		if r == "" {
			r = string(action)
		}
		series.skipCounts[r]++
	}
	for k, v := range sanitizeMetrics(customMetrics) {
		if _, exists := series.customMetrics[k]; !exists && len(series.customMetrics) >= maxCustomMetricsPerKey {
			continue
		}
		series.customMetrics[k] += v
	}
}

// RecordRouteEvaluation 记录一次请求路由评估以及是否发生全部候选耗尽。
func (c *MetricsCollector) RecordRouteEvaluation(exhausted bool) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.routeEvaluations++
	if exhausted {
		c.routeExhausted++
	}
	c.mu.Unlock()
}

// RecordQuotaCharge 记录实际扣额次数。
func (c *MetricsCollector) RecordQuotaCharge(count int64) {
	if c == nil || count <= 0 {
		return
	}
	c.mu.Lock()
	c.quotaChargedCalls += count
	c.mu.Unlock()
}

// RecordQuotaSettlement 记录已扣额配额的结算结果与上游判卷差异。
func (c *MetricsCollector) RecordQuotaSettlement(status QuotaStatus, upstreamDiscrepancy bool) {
	if c == nil {
		return
	}
	c.mu.Lock()
	switch status {
	case QuotaCompleted:
		c.quotaCompletedCalls++
	case QuotaFailed:
		c.quotaFailedCalls++
	case QuotaUnknown:
		c.quotaUnknownCalls++
	}
	if upstreamDiscrepancy {
		c.quotaUpstreamDiscrepancy++
	}
	c.mu.Unlock()
}

// RecordQuotaDiscrepancy 记录扣额与上游 429/限流反馈或判卷不一致事件。
func (c *MetricsCollector) RecordQuotaDiscrepancy() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.quotaUpstreamDiscrepancy++
	c.mu.Unlock()
}

// Snapshot 生成并发安全的监控指标快照。
func (c *MetricsCollector) Snapshot(events EventBusStats) ExtensionMetricsSnapshot {
	out := ExtensionMetricsSnapshot{
		CollectedAt: time.Now().Unix(),
		Hooks:       make([]HookMetricsSnapshot, 0),
		Events:      events,
	}
	if c == nil {
		return out
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	keys := make([]metricsSeriesKey, 0, len(c.hooks))
	for k := range c.hooks {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b metricsSeriesKey) int {
		if a.ExtensionID != b.ExtensionID {
			return strings.Compare(a.ExtensionID, b.ExtensionID)
		}
		return strings.Compare(a.Hook, b.Hook)
	})

	for _, k := range keys {
		s := c.hooks[k]
		errRate := 0.0
		if s.totalCalls > 0 {
			errRate = float64(s.errorCalls) / float64(s.totalCalls)
		}
		p50, p95, p99 := computeQuantiles(s.samples[:s.sampleCount])
		item := HookMetricsSnapshot{
			ExtensionID:   k.ExtensionID,
			Hook:          k.Hook,
			TotalCalls:    s.totalCalls,
			ErrorCalls:    s.errorCalls,
			ErrorRate:     errRate,
			DurationMSP50: p50,
			DurationMSP95: p95,
			DurationMSP99: p99,
		}
		if len(s.skipCounts) > 0 {
			item.SkipCounts = maps.Clone(s.skipCounts)
		}
		if len(s.customMetrics) > 0 {
			item.CustomMetrics = maps.Clone(s.customMetrics)
		}
		out.Hooks = append(out.Hooks, item)
	}

	exhaustedRate := 0.0
	if c.routeEvaluations > 0 {
		exhaustedRate = float64(c.routeExhausted) / float64(c.routeEvaluations)
	}
	out.Route = RouteMetricsSnapshot{
		Evaluations:   c.routeEvaluations,
		Exhausted:     c.routeExhausted,
		ExhaustedRate: exhaustedRate,
	}
	out.Quota = QuotaMetricsSnapshot{
		ChargedCalls:             c.quotaChargedCalls,
		CompletedCalls:           c.quotaCompletedCalls,
		FailedCalls:              c.quotaFailedCalls,
		UnknownCalls:             c.quotaUnknownCalls,
		UpstreamDiscrepancyCount: c.quotaUpstreamDiscrepancy,
	}
	return out
}

func computeQuantiles(samples []float64) (p50, p95, p99 float64) {
	n := len(samples)
	if n == 0 {
		return 0, 0, 0
	}
	sorted := append([]float64(nil), samples...)
	slices.Sort(sorted)
	pick := func(q float64) float64 {
		idx := int(math.Ceil(q*float64(n))) - 1
		if idx < 0 {
			idx = 0
		}
		if idx >= n {
			idx = n - 1
		}
		return sorted[idx]
	}
	return pick(0.50), pick(0.95), pick(0.99)
}

// MetricsSnapshot 返回当前扩展管理器的指标与分位数统计快照。
func (m *Manager) MetricsSnapshot() ExtensionMetricsSnapshot {
	if m == nil {
		return ExtensionMetricsSnapshot{CollectedAt: time.Now().Unix(), Hooks: []HookMetricsSnapshot{}}
	}
	return m.metrics.Snapshot(m.EventBusStats())
}

// RecordRouteEvaluation 记录路由评估结果及候选是否全部耗尽。
func (m *Manager) RecordRouteEvaluation(exhausted bool) {
	if m == nil || m.metrics == nil {
		return
	}
	m.metrics.RecordRouteEvaluation(exhausted)
}

// RecordQuotaDiscrepancy 记录扣额与上游反馈或结算不一致事件。
func (m *Manager) RecordQuotaDiscrepancy() {
	if m == nil || m.metrics == nil {
		return
	}
	m.metrics.RecordQuotaDiscrepancy()
}
