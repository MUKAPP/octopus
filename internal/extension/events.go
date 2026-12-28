package extension

import (
	"context"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bestruirui/octopus/internal/model"
)

const (
	EventChannelCreated = "channel.created"
	EventChannelUpdated = "channel.updated"
	EventChannelDeleted = "channel.deleted"
	EventChannelEnabled = "channel.enabled"

	EventGroupCreated = "group.created"
	EventGroupUpdated = "group.updated"
	EventGroupDeleted = "group.deleted"

	EventAPIKeyCreated = "apikey.created"
	EventAPIKeyUpdated = "apikey.updated"
	EventAPIKeyDeleted = "apikey.deleted"

	EventModelUpdated   = "model.updated"
	EventModelDeleted   = "model.deleted"
	EventSettingUpdated = "setting.updated"

	eventQueueCapacity = 256
	maxEventStrLen     = 512
	maxEventKeys       = 64
	maxEventSliceLen   = 128
	maxEventDepth      = 6
)

var allKnownDomainEvents = map[string]struct{}{
	EventChannelCreated: {},
	EventChannelUpdated: {},
	EventChannelDeleted: {},
	EventChannelEnabled: {},
	EventGroupCreated:   {},
	EventGroupUpdated:   {},
	EventGroupDeleted:   {},
	EventAPIKeyCreated:  {},
	EventAPIKeyUpdated:  {},
	EventAPIKeyDeleted:  {},
	EventModelUpdated:   {},
	EventModelDeleted:   {},
	EventSettingUpdated: {},
}

func isKnownDomainEvent(name string) bool {
	_, ok := allKnownDomainEvents[strings.TrimSpace(name)]
	return ok
}

// DomainEvent 描述事务提交后发布的脱敏领域事件。
type DomainEvent struct {
	Name       string         `json:"name"`
	OccurredAt int64          `json:"occurredAt"`
	Payload    map[string]any `json:"payload,omitempty"`
}

// EventBusStats 描述有界异步事件总线计数。
type EventBusStats struct {
	Enqueued  int64 `json:"enqueued"`
	Processed int64 `json:"processed"`
	Dropped   int64 `json:"dropped"`
}

type eventBus struct {
	mu        sync.RWMutex
	queue     chan DomainEvent
	done      chan struct{}
	stopped   bool
	enqueued  atomic.Int64
	processed atomic.Int64
	dropped   atomic.Int64
}

func newEventBus() *eventBus {
	return &eventBus{
		queue: make(chan DomainEvent, eventQueueCapacity),
		done:  make(chan struct{}),
	}
}

func (m *Manager) startEventBus() {
	if m == nil || m.events == nil {
		return
	}
	go func() {
		defer close(m.events.done)
		for ev := range m.events.queue {
			m.dispatchDomainEvent(ev)
		}
	}()
}

func (m *Manager) stopEventBus() {
	if m == nil || m.events == nil {
		return
	}
	m.events.mu.Lock()
	if !m.events.stopped {
		m.events.stopped = true
		close(m.events.queue)
	}
	m.events.mu.Unlock()
	<-m.events.done
}

// PublishEvent 在事务提交后非阻塞发布脱敏领域事件；队列满或停用时丢弃而不影响业务写入。
func (m *Manager) PublishEvent(event DomainEvent) {
	if m == nil || m.events == nil {
		return
	}
	event.Name = strings.TrimSpace(event.Name)
	if !isKnownDomainEvent(event.Name) {
		return
	}
	if event.OccurredAt == 0 {
		event.OccurredAt = time.Now().Unix()
	}
	event.Payload = sanitizeEventPayload(event.Payload)

	m.events.mu.RLock()
	defer m.events.mu.RUnlock()
	if m.events.stopped {
		return
	}
	select {
	case m.events.queue <- event:
		m.events.enqueued.Add(1)
	default:
		m.events.dropped.Add(1)
	}
}

// EventBusStats 返回事件总线统计快照。
func (m *Manager) EventBusStats() EventBusStats {
	if m == nil || m.events == nil {
		return EventBusStats{}
	}
	return EventBusStats{
		Enqueued:  m.events.enqueued.Load(),
		Processed: m.events.processed.Load(),
		Dropped:   m.events.dropped.Load(),
	}
}

func (m *Manager) dispatchDomainEvent(ev DomainEvent) {
	snap := m.Snapshot()
	if snap == nil || snap.DisableExtensions {
		m.events.processed.Add(1)
		return
	}
	subscribers := make([]*ActiveExtension, 0)
	for _, ae := range snap.Extensions {
		if ae == nil || !ae.Available || ae.Compiled == nil || ae.Manifest == nil {
			continue
		}
		if !ae.GrantedPermissions.Has(PermEventsSubscribe) {
			continue
		}
		if _, ok := ae.Compiled.DeclaredEvents[ev.Name]; ok {
			subscribers = append(subscribers, ae)
		}
	}
	slices.SortFunc(subscribers, func(a, b *ActiveExtension) int {
		if a.Record.Priority != b.Record.Priority {
			return a.Record.Priority - b.Record.Priority
		}
		return strings.Compare(a.Record.ID, b.Record.ID)
	})

	hookName := Hook("event:" + ev.Name)
	for _, ae := range subscribers {
		fnName := ae.Compiled.DeclaredEvents[ev.Name]
		timeout := time.Duration(ae.Manifest.EffectiveTimeoutMS()) * time.Millisecond
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		input := map[string]any{
			"event":      ev.Name,
			"occurredAt": ev.OccurredAt,
			"payload":    DeepCopyMap(ev.Payload),
		}
		if ae.GrantedPermissions.Has(PermConfigRead) {
			input["config"] = DeepCopyMap(ae.InstanceConfig)
		}
		_, dur, err := ExecuteNamedFunction(ctx, ae.Compiled, "events", fnName, input, ae.GrantedPermissions, m.buildCallbacks(ae, &HookContextInput{}))
		cancel()

		binding := &CompiledBinding{
			Record:    model.ExtensionBinding{ExtensionID: ae.Record.ID, Mode: "observe"},
			Extension: ae,
		}
		if err != nil {
			m.recordAudit(context.Background(), 0, binding, nil, hookName, ActionPass, "event_error", sanitizeReasonCode(err.Error()), "", nil, dur, "")
			if m.metrics != nil {
				m.metrics.RecordHookExecution(ae.Record.ID, hookName, dur, ActionPass, "event_error", err, nil)
			}
			continue
		}
		m.recordAudit(context.Background(), 0, binding, nil, hookName, ActionPass, "event_ok", "", "", nil, dur, "")
		if m.metrics != nil {
			m.metrics.RecordHookExecution(ae.Record.ID, hookName, dur, ActionPass, "event_ok", nil, nil)
		}
	}
	m.events.processed.Add(1)
}

func isSensitiveEventKey(key string) bool {
	norm := strings.ToLower(strings.TrimSpace(key))
	norm = strings.ReplaceAll(norm, "-", "")
	norm = strings.ReplaceAll(norm, "_", "")
	switch norm {
	case "channelkey", "apikey", "customheader", "customheaders", "headervalue",
		"secret", "password", "passwd", "token", "accesstoken", "refreshtoken",
		"privatekey", "authorization", "proxyauthorization", "cookie", "setcookie",
		"channelproxy", "keys", "rawbody", "body":
		return true
	default:
		return false
	}
}

func sanitizeEventPayload(raw map[string]any) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	v, ok := sanitizeEventValue(raw, 0).(map[string]any)
	if !ok || len(v) == 0 {
		return nil
	}
	return v
}

func sanitizeEventValue(v any, depth int) any {
	if depth > maxEventDepth || v == nil {
		return nil
	}
	switch tv := v.(type) {
	case bool, int, int64, float64:
		return tv
	case string:
		if len(tv) > maxEventStrLen {
			return tv[:maxEventStrLen]
		}
		return tv
	case []string:
		limit := min(len(tv), maxEventSliceLen)
		out := make([]string, 0, limit)
		for i := 0; i < limit; i++ {
			s := tv[i]
			if len(s) > maxEventStrLen {
				s = s[:maxEventStrLen]
			}
			out = append(out, s)
		}
		return out
	case []int:
		limit := min(len(tv), maxEventSliceLen)
		return append([]int(nil), tv[:limit]...)
	case []any:
		limit := min(len(tv), maxEventSliceLen)
		out := make([]any, 0, limit)
		for i := 0; i < limit; i++ {
			if sv := sanitizeEventValue(tv[i], depth+1); sv != nil {
				out = append(out, sv)
			}
		}
		return out
	case map[string]any:
		out := make(map[string]any, min(len(tv), maxEventKeys))
		for k, val := range tv {
			if len(out) >= maxEventKeys {
				break
			}
			if isSensitiveEventKey(k) {
				continue
			}
			sv := sanitizeEventValue(val, depth+1)
			if sv != nil {
				out[k] = sv
			}
		}
		return out
	default:
		return nil
	}
}
