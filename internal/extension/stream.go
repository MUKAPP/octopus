package extension

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bestruirui/octopus/internal/utils/log"
)

const (
	MaxStreamEventBytes = 64 << 10
	MaxStreamBytes      = 8 << 20
	StreamEventBudget   = 25 * time.Millisecond
	StreamTotalBudget   = 250 * time.Millisecond
	streamQueueSize     = 32
)

// StreamStats 是单次上游流的宿主观测计数，不用于用量或配额结算。
type StreamStats struct {
	Enqueued       int64
	Processed      int64
	Dropped        int64
	BudgetExceeded int64
}

type streamObservation struct {
	typeName string
	data     []byte
	terminal bool
	index    int
}

// StreamSession 固定在途版本和绑定，给同步改写与异步观测分别限制整流开销。
// Process 按上游事件顺序调用；Close 可与取消中的 Process 并发，不等待观测订阅。
type StreamSession struct {
	manager             *Manager
	input               HookContextInput
	enforce, observe    []*CompiledBinding
	ctx                 context.Context
	cancel              context.CancelFunc
	queue               chan streamObservation
	mu                  sync.Mutex
	closed              bool
	processMu           sync.Mutex
	elapsed             time.Duration
	bytes               int
	enqueued, processed atomic.Int64
	dropped, exceeded   atomic.Int64
}

// NewStreamSession 只在有匹配的流 Hook 时创建有界队列和一个消费者。
func (m *Manager) NewStreamSession(ctx context.Context, snap *Snapshot, scope BindingScope, in *HookContextInput) *StreamSession {
	if m == nil || snap == nil || !snap.HasHook(HookOnStreamEvent) || in == nil {
		return nil
	}
	s := &StreamSession{manager: m, input: *in}
	for _, b := range snap.MatchBindings(scope) {
		ae := b.Extension
		if ae == nil || !ae.Available || ae.Compiled == nil || !ae.Compiled.DeclaredHooks[HookOnStreamEvent] {
			continue
		}
		if b.Record.Mode == "observe" {
			s.observe = append(s.observe, b)
		} else {
			s.enforce = append(s.enforce, b)
		}
	}
	if len(s.enforce)+len(s.observe) == 0 {
		return nil
	}
	// 异步消费者不保留 Gin/relay 状态，头与路由独立复制，快照正文和分析器保持只读。
	s.input.InboundHeaders = in.InboundHeaders.Clone()
	s.input.OutboundHeaders = in.OutboundHeaders.Clone()
	s.input.ResponseHeaders = in.ResponseHeaders.Clone()
	if in.Route != nil {
		route := *in.Route
		s.input.Route = &route
	}
	s.ctx, s.cancel = context.WithCancel(ctx)
	s.queue = make(chan streamObservation, streamQueueSize)
	go s.consume()
	return s
}

// Process 超预算时保留原始事件；观测只复制有界原始事件，不参与转发背压。
func (s *StreamSession) Process(ctx context.Context, eventType string, data []byte, terminal bool, index int) *Verdict {
	unchanged := &Verdict{Action: ActionPass, Body: data}
	if s == nil {
		return unchanged
	}
	s.processMu.Lock()
	defer s.processMu.Unlock()
	if ctx.Err() != nil || s.ctx.Err() != nil {
		return unchanged
	}
	if len(data) > MaxStreamEventBytes || len(data) > MaxStreamBytes-s.bytes {
		s.exceeded.Add(1)
		s.dropped.Add(int64(len(s.observe)))
		return unchanged
	}
	s.bytes += len(data)
	s.enqueue(streamObservation{typeName: eventType, data: data, terminal: terminal, index: index})
	if len(s.enforce) == 0 {
		return unchanged
	}
	remaining := StreamTotalBudget - s.elapsed
	if remaining <= 0 {
		s.exceeded.Add(1)
		return unchanged
	}
	start := time.Now()
	eventCtx, cancel := context.WithTimeout(s.ctx, min(StreamEventBudget, remaining))
	v := s.manager.runStreamEvent(eventCtx, s.enforce, &s.input, eventType, data, terminal, index)
	if eventCtx.Err() == context.DeadlineExceeded {
		s.exceeded.Add(1)
	}
	cancel()
	s.elapsed += time.Since(start)
	return v
}

func (s *StreamSession) enqueue(event streamObservation) {
	if len(s.observe) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.ctx.Err() != nil || len(s.queue) == cap(s.queue) {
		s.dropped.Add(int64(len(s.observe)))
		return
	}
	event.data = bytes.Clone(event.data)
	select {
	case s.queue <- event:
		s.enqueued.Add(int64(len(s.observe)))
	default:
		s.dropped.Add(int64(len(s.observe)))
	}
}

func (s *StreamSession) consume() {
	defer s.report()
	var elapsed time.Duration
	for {
		var event streamObservation
		select {
		case <-s.ctx.Done():
			s.Close()
			for range s.queue {
				s.dropped.Add(int64(len(s.observe)))
			}
			return
		case next, ok := <-s.queue:
			if !ok {
				return
			}
			event = next
		}
		for _, b := range s.observe {
			if s.ctx.Err() != nil || elapsed >= StreamTotalBudget {
				s.dropped.Add(1)
				continue
			}
			start := time.Now()
			ctx, cancel := context.WithTimeout(s.ctx, min(StreamEventBudget, StreamTotalBudget-elapsed))
			s.manager.runStreamEvent(ctx, []*CompiledBinding{b}, &s.input, event.typeName, event.data, event.terminal, event.index)
			if ctx.Err() == context.DeadlineExceeded {
				s.exceeded.Add(1)
			}
			cancel()
			elapsed += time.Since(start)
			s.processed.Add(1)
		}
	}
}

// Close 取消在途订阅并计入未消费的事件；总结异步保存，不延迟响应或配额结算。
func (s *StreamSession) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.closed = true
		s.cancel()
		close(s.queue)
	}
}

func (s *StreamSession) Stats() StreamStats {
	if s == nil {
		return StreamStats{}
	}
	return StreamStats{s.enqueued.Load(), s.processed.Load(), s.dropped.Load(), s.exceeded.Load()}
}

func (s *StreamSession) report() {
	// Close 可并发打断同步改写；总结等待其计数完成，但不让客户端等待总结。
	s.processMu.Lock()
	stats := s.Stats()
	s.processMu.Unlock()
	if stats.Dropped > 0 || stats.BudgetExceeded > 0 {
		log.Warnf("extension stream request=%s enqueued=%d processed=%d dropped=%d budget_exceeded=%d", s.input.RequestID, stats.Enqueued, stats.Processed, stats.Dropped, stats.BudgetExceeded)
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(s.ctx), 100*time.Millisecond)
	defer cancel()
	bindings := append(append([]*CompiledBinding(nil), s.enforce...), s.observe...)
	for _, b := range bindings {
		s.manager.recordAuditContext(ctx, parseRequestID(s.input.RequestID), b, s.input.Route, HookOnStreamEvent, ActionPass, "stream_summary", "", "", map[string]any{
			"stream_enqueued": stats.Enqueued, "stream_processed": stats.Processed,
			"stream_dropped": stats.Dropped, "stream_budget_exceeded": stats.BudgetExceeded,
		}, 0, s.input.OriginalModel)
	}
}

// IsStreamEndEvent 识别结束整个流的事件，区别于仅结束单个 choice 的只读帧。
func IsStreamEndEvent(eventType string, data []byte) bool {
	if bytes.Equal(bytes.TrimSpace(data), []byte("[DONE]")) || eventType == "message_stop" || eventType == "response.completed" {
		return true
	}
	if eventType == "" && (bytes.Contains(data, []byte(`"message_stop"`)) || bytes.Contains(data, []byte(`"response.completed"`))) {
		var payload struct {
			Type string `json:"type"`
		}
		return json.Unmarshal(data, &payload) == nil && (payload.Type == "message_stop" || payload.Type == "response.completed")
	}
	return false
}

func streamPatchBlockReason(data []byte, terminal bool) string {
	if terminal {
		return "terminal_event_protected"
	}
	if trimmed := bytes.TrimSpace(data); len(trimmed) == 0 || trimmed[0] != '{' {
		return "non_json_event"
	}
	return ""
}

// 计费、协议身份与终态字段即使通过替换祖先对象或新增字段也不能改变。
func validateStreamFacts(before, after []byte) error {
	oldDoc, err := decodeJSONPreserveNumbers(before)
	if err != nil {
		return err
	}
	newDoc, err := decodeJSONPreserveNumbers(after)
	if err != nil {
		return err
	}
	facts := func(doc any) map[string]any {
		out := make(map[string]any)
		var visit func(any, string)
		visit = func(value any, path string) {
			switch v := value.(type) {
			case map[string]any:
				for key, child := range v {
					next := path + "/" + strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1")
					switch key {
					case "usage", "usageMetadata", "id", "model", "modelVersion", "error", "errors", "type", "status", "index", "finish_reason", "finishReason", "stop_reason", "stopReason", "stop_sequence":
						out[next] = child
					}
					visit(child, next)
				}
			case []any:
				for i, child := range v {
					visit(child, path+"/"+strconv.Itoa(i))
				}
			}
		}
		visit(doc, "")
		return out
	}
	if !reflect.DeepEqual(facts(oldDoc), facts(newDoc)) {
		return errors.New("stream protocol facts are protected")
	}
	return nil
}

// choice/block 的结束帧仍可能后接 usage；只保护该帧，不提前结束上游读取。
func hasStreamTerminalFact(data []byte) bool {
	doc, err := decodeJSONPreserveNumbers(data)
	if err != nil {
		return false
	}
	var terminal func(any) bool
	terminal = func(value any) bool {
		switch v := value.(type) {
		case map[string]any:
			for key, child := range v {
				switch key {
				case "finish_reason", "finishReason", "stop_reason", "stopReason":
					if reason, ok := child.(string); ok && reason != "" {
						return true
					}
				}
				if terminal(child) {
					return true
				}
			}
		case []any:
			for _, child := range v {
				if terminal(child) {
					return true
				}
			}
		}
		return false
	}
	return terminal(doc)
}
