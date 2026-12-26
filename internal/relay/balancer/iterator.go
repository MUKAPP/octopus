package balancer

import (
	"fmt"
	"time"

	"github.com/bestruirui/octopus/internal/model"
)

// Iterator 统一的负载均衡迭代器
// 内部编排：策略排序 + 粘性优先 + 决策追踪
type Iterator struct {
	candidates []model.GroupItem
	index      int
	stickyIdx  int    // 粘性通道在 candidates 中的位置，-1 表示无
	modelName  string // 请求模型名（用于熔断检查）

	// 内嵌追踪
	attempts []model.ChannelAttempt
	count    int
}

// NewIterator 创建负载均衡迭代器
// 自动处理：策略排序 + 粘性通道提前
func NewIterator(group model.Group, apiKeyID int, requestModel string) *Iterator {
	b := GetBalancer(group.Mode)
	candidates := b.Candidates(group.Items)

	stickyIdx := -1
	if group.SessionKeepTime > 0 {
		stickyTTL := time.Duration(group.SessionKeepTime) * time.Second
		if sticky := GetSticky(apiKeyID, requestModel, stickyTTL); sticky != nil {
			for i, item := range candidates {
				if item.ChannelID == sticky.ChannelID {
					if i > 0 {
						// 将粘性通道移到最前面
						stickyItem := candidates[i]
						copy(candidates[1:i+1], candidates[0:i])
						candidates[0] = stickyItem
					}
					stickyIdx = 0
					break
				}
			}
		}
	}

	return &Iterator{
		candidates: candidates,
		index:      -1,
		stickyIdx:  stickyIdx,
		modelName:  requestModel,
	}
}

// Next 移动到下一个候选，返回 false 表示遍历完成
func (it *Iterator) Next() bool {
	it.index++
	return it.index < len(it.candidates)
}

// Item 返回当前候选的 GroupItem
func (it *Iterator) Item() model.GroupItem {
	return it.candidates[it.index]
}

// IsSticky 当前候选是否为粘性通道
func (it *Iterator) IsSticky() bool {
	return it.stickyIdx >= 0 && it.index == it.stickyIdx
}

// Len 返回候选列表长度
func (it *Iterator) Len() int {
	return len(it.candidates)
}

// Index 返回当前迭代位置（0-based）
func (it *Iterator) Index() int {
	return it.index
}

// Rewind 重置候选位置，保留尝试记录。
func (it *Iterator) Rewind() { it.index = -1 }

// Skip 记录当前通道被跳过（通道禁用、无Key、类型不兼容等）
func (it *Iterator) Skip(channelID, channelKeyID int, channelName, msg string) {
	it.SkipWithExtension(channelID, channelKeyID, channelName, msg, nil)
}

// SkipWithExtension 记录候选被跳过并附带结构化扩展决策摘要。
func (it *Iterator) SkipWithExtension(channelID, channelKeyID int, channelName, msg string, ext *model.AttemptExtensionDecision) {
	it.count++
	it.attempts = append(it.attempts, model.ChannelAttempt{
		ChannelID:         channelID,
		ChannelKeyID:      channelKeyID,
		ChannelName:       channelName,
		ModelName:         it.candidates[it.index].ModelName,
		RateMultiplier:    it.candidates[it.index].RateMultiplier,
		AttemptNum:        it.count,
		Status:            model.AttemptSkipped,
		Sticky:            it.IsSticky(),
		Msg:               msg,
		ExtensionDecision: ext,
	})
}

// Candidates 返回当前候选快照的只读副本。
func (it *Iterator) Candidates() []model.GroupItem {
	return append([]model.GroupItem(nil), it.candidates...)
}

// FilterAndReorder 在已授权的候选集合内过滤和重排，不会加入新渠道。
func (it *Iterator) FilterAndReorder(allow func(model.GroupItem) bool, preferredChannelOrder []int) {
	var stickyItem model.GroupItem
	hasSticky := it.stickyIdx >= 0 && it.stickyIdx < len(it.candidates)
	if hasSticky {
		stickyItem = it.candidates[it.stickyIdx]
	}

	filtered := make([]model.GroupItem, 0, len(it.candidates))
	for _, item := range it.candidates {
		if allow != nil && !allow(item) {
			continue
		}
		filtered = append(filtered, item)
	}

	if len(preferredChannelOrder) > 0 && len(filtered) > 1 {
		ordered := make([]model.GroupItem, 0, len(filtered))
		used := make([]bool, len(filtered))
		for _, chID := range preferredChannelOrder {
			for i, item := range filtered {
				if !used[i] && item.ChannelID == chID {
					ordered = append(ordered, item)
					used[i] = true
				}
			}
		}
		for i, item := range filtered {
			if !used[i] {
				ordered = append(ordered, item)
			}
		}
		filtered = ordered
	}

	it.candidates = filtered
	it.stickyIdx = -1
	if hasSticky {
		for i, item := range it.candidates {
			if item.ChannelID == stickyItem.ChannelID && item.ModelName == stickyItem.ModelName {
				it.stickyIdx = i
				break
			}
		}
	}
	it.index = -1
}

// SkipCircuitBreak 检查熔断状态，若已熔断自动记录（含剩余冷却时间）并返回 true。
// 状态读取不会抢占 Open -> HalfOpen 的探针；探针由调用方在准备完成后单独取得。
func (it *Iterator) SkipCircuitBreak(channelID, channelKeyID int, channelName string) bool {
	modelName := it.candidates[it.index].ModelName
	state, remaining := GetCircuitState(channelID, channelKeyID, modelName)
	if state == StateClosed {
		return false
	}
	msg := "circuit breaker tripped"
	if remaining > 0 {
		msg = fmt.Sprintf("circuit breaker tripped, remaining cooldown: %ds", int(remaining.Seconds()))
	}
	it.count++
	it.attempts = append(it.attempts, model.ChannelAttempt{
		ChannelID:      channelID,
		ChannelKeyID:   channelKeyID,
		ChannelName:    channelName,
		ModelName:      modelName,
		RateMultiplier: it.candidates[it.index].RateMultiplier,
		AttemptNum:     it.count,
		Status:         model.AttemptCircuitBreak,
		Sticky:         it.IsSticky(),
		Msg:            msg,
	})
	return true
}

// StartAttempt 开始一次真实转发尝试，返回 Span 用于记录结果
func (it *Iterator) StartAttempt(channelID, channelKeyID int, channelName, channelKeyRemark string) *AttemptSpan {
	it.count++
	now := time.Now()
	return &AttemptSpan{
		attempt: model.ChannelAttempt{
			ChannelID:        channelID,
			ChannelKeyID:     channelKeyID,
			ChannelKeyRemark: channelKeyRemark,
			ChannelName:      channelName,
			ModelName:        it.candidates[it.index].ModelName,
			RateMultiplier:   it.candidates[it.index].RateMultiplier,
			AttemptNum:       it.count,
			StartedAtMS:      now.UnixMilli(),
			Sticky:           it.IsSticky(),
		},
		startTime: now,
		iter:      it,
	}
}

// Attempts 返回所有决策记录（交给日志模块持久化）
func (it *Iterator) Attempts() []model.ChannelAttempt {
	return it.attempts
}

// AttemptSpan 管理单次通道尝试的生命周期（计时、状态、结果）
type AttemptSpan struct {
	attempt   model.ChannelAttempt
	startTime time.Time
	iter      *Iterator
	ended     bool
}

// End 结束尝试：设置状态，自动计算耗时，追加到 Iterator
func (s *AttemptSpan) End(status model.AttemptStatus, msg string, upstreamStatusCode int) {
	if s.ended {
		return
	}
	s.ended = true
	s.attempt.Status = status
	s.attempt.Duration = int(time.Since(s.startTime).Milliseconds())
	s.attempt.Msg = msg
	s.attempt.UpstreamStatusCode = upstreamStatusCode
	s.iter.attempts = append(s.iter.attempts, s.attempt)
}

// Duration 返回从开始到现在的耗时
func (s *AttemptSpan) Duration() time.Duration {
	return time.Since(s.startTime)
}

// Attempt returns a copy of the current attempt metadata.
func (s *AttemptSpan) Attempt() model.ChannelAttempt {
	return s.attempt
}
