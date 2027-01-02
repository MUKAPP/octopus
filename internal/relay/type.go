package relay

import (
	"context"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bestruirui/octopus/internal/extension"
	"github.com/bestruirui/octopus/internal/extension/conversation"
	dbmodel "github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/op"
	"github.com/bestruirui/octopus/internal/relay/balancer"
	"github.com/gin-gonic/gin"
	"github.com/looplj/axonhub/llm"
	"github.com/looplj/axonhub/llm/httpclient"
	"github.com/looplj/axonhub/llm/transformer"
)

type relayAttemptContextKey struct{}

type relayItemKey struct {
	channelID int
	modelName string
}

type relaySelectionKey struct {
	channelID int
	keyID     int
	modelName string
}

type relayDeferReason uint8

const (
	relayDeferCircuit relayDeferReason = iota
	relayDeferCooldown
	relayDeferExtension
)

// inboundStages 在入站补丁前固定原文；标准化视图在解析补丁后独立更新。
type inboundStages struct {
	raw, normalized            *conversation.Snapshot
	rawJSON, beforeParsedPatch []byte
}

type relayRun struct {
	c               *gin.Context
	inAdapter       transformer.Inbound
	inboundType     llm.APIFormat
	internalRequest *llm.Request
	metrics         *RelayMetrics
	iter            *balancer.Iterator
	group           dbmodel.Group
	probe           bool
	reopenCircuits  bool // 全部候选熔断时，本请求的兜底转发不再受单探针限制

	// clientHeaders 保存受支持压缩编码解码前的入站头快照，供 {client_header:NAME} 占位符使用；
	// nil 表示普通请求，占位符直接读取现有 Gin 入站头。
	clientHeaders http.Header

	// 扩展运行时在请求初始化时固定快照，热重载不影响在途请求。
	extManager           *extension.Manager
	extSnapshot          *extension.Snapshot
	originalRequestModel string
	sessionIdentity      conversation.SessionIdentity
	stages               inboundStages
	extSkippedChannels   map[int]struct{}
	extDeferredChannels  map[int]bool
	extRejectedErr       *relayExtensionRejectError

	tried         map[relaySelectionKey]struct{}
	deferred      map[relaySelectionKey]relayDeferReason
	deferredItems map[relayItemKey]bool

	candidateStarted   bool
	candidateItemIndex int
	candidateLoaded    bool
	candidateDone      bool
	candidateKeyIndex  int
	candidateChannel   *dbmodel.Channel

	attemptCancelMu sync.Mutex
	attemptCancel   context.CancelFunc
	attemptContext  context.Context
}

// relayAttempt 保存一次上游通道尝试的状态。
type relayAttempt struct {
	*relayRun

	outAdapter       transformer.Outbound
	channel          *dbmodel.Channel
	usedKey          dbmodel.ChannelKey
	attemptIndex     int
	attemptRequest   *llm.Request
	preparedOutbound *httpclient.Request
	debugStages      op.RelayLogDebugStages
	auditCorrelation *extension.AuditCorrelation
	quotaLeases      []*extension.QuotaLease
	quotaMu          sync.Mutex // 流式预读可能在主协程取消并结算时仍处于发送门。
	quotaCharged     bool

	// 原始模型名只归属当前尝试，取消后晚到的流事件不能写入共享 metrics。
	modelNamesMu       sync.Mutex
	upstreamModelName  string
	responseModelName  string
	capturedResponseID string
	usageMetadata      relayUsageCollector

	// 原始 HTTP 响应和错误只归属当前尝试，避免取消后的晚到响应污染下一次尝试。
	upstreamStatusCode atomic.Int32
	upstreamErrorMu    sync.Mutex
	upstreamError      *relayUpstreamError

	// responseCommitted is true once the downstream status/headers have been written.
	responseCommitted bool

	// 首 token 截止时间覆盖 HTTP 请求、pipeline 预读与客户端首事件写入，不能在预读后重新计时。
	firstTokenDeadline time.Time

	// streamEventWritten 表示至少一个真实模型事件已经写入客户端。
	streamEventWritten bool
	streamErrorWritten bool

	// streamTerminated 表示终止帧已经写入客户端；它不计入首 token。
	streamTerminated        bool
	clientStreamWriteFailed bool
}

func (ra *relayAttempt) effectiveRequest() *llm.Request {
	if ra.attemptRequest != nil {
		return ra.attemptRequest
	}
	return ra.internalRequest
}

func (ra *relayAttempt) responseFinalized() bool {
	return ra.streamEventWritten || ra.streamTerminated || ra.clientStreamWriteFailed
}

// outboundFormat 返回本次尝试实际生效的出站协议；多协议渠道不能直接依赖 channel.Type。
func (ra *relayAttempt) outboundFormat() llm.APIFormat {
	if ra.outAdapter != nil {
		return ra.outAdapter.APIFormat()
	}
	if ra.channel != nil {
		return ra.channel.Type
	}
	return ""
}

func (r *relayRun) beginAttemptContext() (context.Context, context.CancelFunc) {
	r.attemptCancelMu.Lock()
	if r.attemptCancel != nil {
		r.attemptCancel()
	}
	ctx, cancel := context.WithCancel(context.WithValue(r.c.Request.Context(), relayAttemptContextKey{}, true))
	r.attemptContext = ctx
	r.attemptCancel = cancel
	r.attemptCancelMu.Unlock()
	return ctx, cancel
}
func (r *relayRun) endAttemptContext() {
	r.attemptCancelMu.Lock()
	if r.attemptCancel != nil {
		r.attemptCancel()
	}
	r.attemptCancel = nil
	r.attemptContext = nil
	r.attemptCancelMu.Unlock()
}
