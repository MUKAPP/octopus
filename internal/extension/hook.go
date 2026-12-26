package extension

import "fmt"

// Hook 定义服务端扩展可挂载的生命周期阶段（与 manifest / JS 中的小驼峰命名一致）。
type Hook string

const (
	HookOnRequestReceived       Hook = "onRequestReceived"
	HookOnRequestParsed         Hook = "onRequestParsed"
	HookOnSessionResolved       Hook = "onSessionResolved"
	HookBeforeRoute             Hook = "beforeRoute"
	HookBeforeCandidate         Hook = "beforeCandidate"
	HookBeforeOutboundTransform Hook = "beforeOutboundTransform"
	HookOnOutboundRequest       Hook = "onOutboundRequest"
	HookBeforeDispatch          Hook = "beforeDispatch"
	HookOnOutboundResponse      Hook = "onOutboundResponse"
	HookOnStreamEvent           Hook = "onStreamEvent"
	HookOnError                 Hook = "onError"
	HookOnAttemptFinished       Hook = "onAttemptFinished"
	HookOnRequestFinished       Hook = "onRequestFinished"
	HookOnTaskTick              Hook = "onTaskTick"
)

var allKnownHooks = map[Hook]struct{}{
	HookOnRequestReceived:       {},
	HookOnRequestParsed:         {},
	HookOnSessionResolved:       {},
	HookBeforeRoute:             {},
	HookBeforeCandidate:         {},
	HookBeforeOutboundTransform: {},
	HookOnOutboundRequest:       {},
	HookBeforeDispatch:          {},
	HookOnOutboundResponse:      {},
	HookOnStreamEvent:           {},
	HookOnError:                 {},
	HookOnAttemptFinished:       {},
	HookOnRequestFinished:       {},
	HookOnTaskTick:              {},
}

var supportedHooks = map[Hook]struct{}{
	HookOnRequestReceived:       {},
	HookOnRequestParsed:         {},
	HookOnSessionResolved:       {},
	HookBeforeRoute:             {},
	HookBeforeCandidate:         {},
	HookBeforeOutboundTransform: {},
	HookOnOutboundRequest:       {},
	HookBeforeDispatch:          {},
	HookOnOutboundResponse:      {},
	HookOnStreamEvent:           {},
	HookOnError:                 {},
	HookOnAttemptFinished:       {},
	HookOnRequestFinished:       {},
	HookOnTaskTick:              {},
}

var failClosedDefaultHooks = map[Hook]struct{}{
	HookOnRequestReceived:       {},
	HookOnRequestParsed:         {},
	HookOnSessionResolved:       {},
	HookBeforeRoute:             {},
	HookBeforeCandidate:         {},
	HookBeforeOutboundTransform: {},
	HookOnOutboundRequest:       {},
	HookBeforeDispatch:          {},
}

// ValidateHook 校验 Hook 名称是否已知且已被当前宿主阶段实现。
func ValidateHook(h Hook) error {
	if _, ok := allKnownHooks[h]; !ok {
		return fmt.Errorf("unknown hook: %q", h)
	}
	if _, ok := supportedHooks[h]; !ok {
		return fmt.Errorf("hook %q is not supported in current host version", h)
	}
	return nil
}

// IsHookSupported 返回当前宿主版本是否已实现该 Hook。
func IsHookSupported(h Hook) bool {
	_, ok := supportedHooks[h]
	return ok
}

// IsHookFailClosedDefault 返回指定阶段在扩展执行异常或超时时是否默认 fail-closed。
func IsHookFailClosedDefault(h Hook) bool {
	_, ok := failClosedDefaultHooks[h]
	return ok
}

// IsActionAllowedForHook 返回给定 Hook 阶段是否允许返回该决策动作。
func IsActionAllowedForHook(h Hook, action DecisionAction) bool {
	switch h {
	case HookOnRequestReceived, HookOnRequestParsed, HookBeforeOutboundTransform:
		return action == ActionPass || action == ActionRewriteRequest || action == ActionRejectRequest || action == ActionStop
	case HookOnSessionResolved:
		return action == ActionPass || action == ActionRejectRequest || action == ActionStop
	case HookBeforeRoute:
		return action == ActionPass || action == ActionRankCandidates || action == ActionSkipCandidate || action == ActionRejectRequest || action == ActionStop
	case HookBeforeCandidate:
		return action == ActionPass || action == ActionSkipCandidate || action == ActionDeferCandidate || action == ActionRejectRequest || action == ActionStop
	case HookOnOutboundRequest:
		return action == ActionPass || action == ActionRewriteRequest || action == ActionRewriteHeaders || action == ActionSkipCandidate || action == ActionRejectRequest || action == ActionStop
	case HookBeforeDispatch:
		// beforeDispatch 只能对冻结后的最终请求做只读裁决，禁止任何改写动作。
		return action == ActionPass || action == ActionSkipCandidate || action == ActionDeferCandidate || action == ActionReserveQuota || action == ActionRejectRequest || action == ActionStop
	case HookOnOutboundResponse:
		return action == ActionPass || action == ActionRewriteResp
	case HookOnStreamEvent:
		return action == ActionPass || action == ActionRewriteEvent
	case HookOnError:
		return action == ActionPass || action == ActionRetry || action == ActionRejectRequest || action == ActionStop
	case HookOnAttemptFinished, HookOnRequestFinished, HookOnTaskTick:
		return action == ActionPass
	default:
		return false
	}
}
