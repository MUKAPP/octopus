package relay

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/bestruirui/octopus/internal/extension"
	"github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/op"
	"github.com/bestruirui/octopus/internal/price"
	"github.com/bestruirui/octopus/internal/utils/log"
	"github.com/looplj/axonhub/llm"
	"github.com/tidwall/gjson"
)

// RelayMetrics 负责最终的日志收集与持久化
type RelayMetrics struct {
	pricingChannelID int
	extManager       *extension.Manager
	extSnapshot      *extension.Snapshot
	DebugEnabled     bool
	ID               int64 // Snowflake ID，进行中请求与最终日志共用
	APIKeyID         int
	APIKeyName       string
	RequestModel     string
	OriginalModel    string
	StartTime        time.Time

	patchTracker        *extension.HookPatchTracker
	patchVersion        int64
	extRetryCount       int
	extSelectionRetries map[relaySelectionKey]int
	attemptProbeTaken   bool
	attemptDispatched   atomic.Bool

	// 首 Token 时间
	FirstTokenTime time.Time

	// 请求和最终响应体；InternalResponse 保存实际写回客户端或流式聚合后的 body，不再强制转换成 llm.Response。
	InternalRequest      *llm.Request
	InternalResponse     []byte
	requestLog           requestLogSnapshot
	truncatedStreamBytes int
	streamLosses         streamLogLosses

	// 统计指标
	ActualModel        string
	Stats              model.StatsMetrics
	UpstreamModel      string
	ResponseModel      string
	UpstreamStatusCode int
	CachedTokens       int64
	CacheWriteTokens   int64
	usageMetadata      relayUsageMetadata
	usageRecorded      bool
	ClientProtocol     string

	// 参数覆盖 / 参数追加
	ParamOverride string
	ParamAppend   string
}

func (m *RelayMetrics) RecordUsage(usage *llm.Usage) {
	if usage == nil {
		return
	}

	m.usageRecorded = true
	// 上游用量已按协议标准化；按实际转发模型的有效报价计算成本。
	m.Stats.InputToken = usage.PromptTokens
	m.Stats.OutputToken = usage.CompletionTokens

	tokenDetails := usage.PromptTokensDetails
	m.CachedTokens = 0
	m.CacheWriteTokens = 0
	if tokenDetails != nil {
		m.CachedTokens = tokenDetails.CachedTokens
		m.CacheWriteTokens = tokenDetails.WriteCachedTokens
	}

	modelPrice := price.GetLLMPriceWithSnapshot(m.ActualModel, m.extManager, m.extSnapshot)
	if modelPrice == nil {
		return
	}
	units := model.PriceUsage{ChannelID: m.pricingChannelID, Input: usage.PromptTokens, Output: usage.CompletionTokens, Read: m.CachedTokens, Write: m.CacheWriteTokens}
	if tokenDetails != nil {
		units.Write5m = tokenDetails.WriteCached5MinTokens
		units.Write1h = tokenDetails.WriteCached1HourTokens
	}
	cost := modelPrice.Quote(m.StartTime, units).Cost
	m.Stats.InputCost = cost.Input + cost.Read + cost.Write
	m.Stats.OutputCost = cost.Output
}

func (m *RelayMetrics) Save(ctx context.Context, success bool, err error, attempts []model.ChannelAttempt) {
	duration := time.Since(m.StartTime)

	globalStats := model.StatsMetrics{
		WaitTime:    duration.Milliseconds(),
		InputToken:  m.Stats.InputToken,
		OutputToken: m.Stats.OutputToken,
		InputCost:   m.Stats.InputCost,
		OutputCost:  m.Stats.OutputCost,
	}
	if success {
		globalStats.RequestSuccess = 1
	} else {
		globalStats.RequestFailed = 1
	}

	channelID, channelName, rateMultiplier := finalChannel(attempts)

	// 客户端断开或请求上下文取消后仍要保存最终审计日志与统计，因此持久化阶段主动脱离请求取消信号。
	persistenceCtx := context.WithoutCancel(ctx)

	apiKeyName := m.APIKeyName
	if apiKeyName == "" {
		if apiKey, getErr := op.APIKeyGet(m.APIKeyID, persistenceCtx); getErr == nil {
			apiKeyName = apiKey.Name
		}
	}

	op.StatsTotalUpdate(globalStats)
	op.StatsHourlyUpdate(globalStats)
	op.StatsDailyUpdate(context.Background(), globalStats)
	op.StatsAPIKeyUpdate(m.APIKeyID, globalStats)
	if channelID > 0 {
		// 通道成功/失败和等待时间在每次 attempt 结束时已记录；这里仅把最终响应的用量成本归到实际通道，避免重复计数。
		op.StatsChannelUpdate(channelID, model.StatsMetrics{
			InputToken:  m.Stats.InputToken,
			OutputToken: m.Stats.OutputToken,
			InputCost:   m.Stats.InputCost,
			OutputCost:  m.Stats.OutputCost,
		})
	}

	// 多维日聚合：请求模型、实际上游模型、API Key、最终渠道与成功状态组合。
	// 没有最终渠道或实际上游模型的失败请求照常保存（空身份），不能丢弃失败量。
	usage := model.StatsUsage{
		Date:             m.StartTime.In(time.Local).Format("20060102"),
		RequestModelName: m.RequestModel,
		ActualModelName:  m.ActualModel,
		APIKeyID:         m.APIKeyID,
		APIKeyName:       apiKeyName,
		ChannelID:        channelID,
		ChannelName:      channelName,
		Success:          success,
		CachedToken:      m.CachedTokens,
		StatsMetrics:     globalStats,
	}
	metadata := m.buildRequestMetadata(success, err, duration, attempts, channelID, channelName, rateMultiplier, apiKeyName)
	if err := op.StatsUsageRecordRequest(persistenceCtx, usage, &metadata); err != nil {
		log.Warnf("failed to record request usage: %v", err)
	}

	log.Infof("relay complete: model=%s, channel=%d(%s), success=%t, duration=%dms, input_token=%d, output_token=%d, input_cost=%f, output_cost=%f, total_cost=%f, attempts=%d",
		m.RequestModel, channelID, channelName, success, duration.Milliseconds(),
		m.Stats.InputToken, m.Stats.OutputToken,
		m.Stats.InputCost, m.Stats.OutputCost, m.Stats.InputCost+m.Stats.OutputCost,
		len(attempts))

	m.saveLog(persistenceCtx, err, duration, attempts, channelID, channelName, rateMultiplier, apiKeyName)
}

func finalChannel(attempts []model.ChannelAttempt) (int, string, float64) {
	var lastID int
	var lastName string
	var lastRate float64
	for i := len(attempts) - 1; i >= 0; i-- {
		a := attempts[i]
		if a.Status == model.AttemptSuccess {
			return a.ChannelID, a.ChannelName, a.RateMultiplier
		}
		if a.Status == model.AttemptFailed && lastID == 0 {
			lastID = a.ChannelID
			lastName = a.ChannelName
			lastRate = a.RateMultiplier
		}
	}
	return lastID, lastName, lastRate
}

func (m *RelayMetrics) buildRelayLog(err error, duration time.Duration, attempts []model.ChannelAttempt, channelID int, channelName string, rateMultiplier float64, apiKeyName string) model.RelayLog {
	cachedTokens := int(m.CachedTokens)
	relayLog := model.RelayLog{
		DebugEnabled:       m.DebugEnabled,
		ID:                 m.ID,
		Time:               m.StartTime.Unix(),
		RequestModelName:   m.RequestModel,
		OriginalModelName:  m.OriginalModel,
		ChannelName:        channelName,
		ChannelId:          channelID,
		RateMultiplier:     rateMultiplier,
		ActualModelName:    m.ActualModel,
		UpstreamModelName:  m.UpstreamModel,
		ResponseModelName:  m.ResponseModel,
		UpstreamStatusCode: m.UpstreamStatusCode,
		UseTime:            int(duration.Milliseconds()),
		CachedTokens:       &cachedTokens,
		Attempts:           append([]model.ChannelAttempt(nil), attempts...),
		TotalAttempts:      len(attempts),
	}
	if m.InternalRequest != nil {
		relayLog.ReasoningEffort = m.InternalRequest.ReasoningEffort
	}

	if apiKeyName != "" {
		relayLog.RequestAPIKeyName = apiKeyName
	}

	// 首字时间
	if !m.FirstTokenTime.IsZero() {
		relayLog.Ftut = int(m.FirstTokenTime.Sub(m.StartTime).Milliseconds())
	}

	// 用量
	if m.Stats.InputToken > 0 || m.Stats.OutputToken > 0 {
		relayLog.InputTokens = int(m.Stats.InputToken)
		relayLog.OutputTokens = int(m.Stats.OutputToken)
		relayLog.Cost = m.Stats.InputCost + m.Stats.OutputCost
	}

	relayLog.RequestContent = m.requestContent()
	// 大图在正文裁剪前单独保留，正文仍按原上限和损失规则保存。
	relayLog.ResponseImages = extractRelayLogImages(m.InternalRequest, m.InternalResponse)
	relayLog.ResponseContent, relayLog.ResponseContentTruncated, relayLog.ResponseContentPreview = m.responseContent()
	if err != nil {
		relayLog.Error = compactRelayMessage(err.Error())
	}
	return relayLog
}

func (m *RelayMetrics) responseContent() (string, bool, *model.RelayLogContentPreview) {
	// 工具参数可能在流式聚合时已缩小到正文上限以内，仍须按原规则裁剪各字段。
	if m.truncatedStreamBytes > 0 && json.Valid(m.InternalResponse) {
		losses := m.streamLosses
		w := previewWriter{
			budget:         responseLogMaxBytes,
			streamDropped:  maps.Clone(losses.dropped),
			omissions:      slices.Clone(losses.omittedInputs),
			omittedDetails: losses.omittedDetails,
		}
		if stored, preview, ok := w.build(m.InternalResponse); ok {
			preview.OriginalBytes = m.truncatedStreamBytes
			// 未遍历到的路径（例如整个父项被省略）仍需计入汇总。
			preview.OmittedDetails += len(w.streamDropped)
			if len(losses.dropped) == 0 && len(losses.omittedInputs) == 0 && losses.omittedDetails == 0 {
				preview.OmittedDetails++ // 整块跳过，无法定位到具体字段。
			}
			return stored, true, preview
		}
	}
	return buildRelayLogContent(m.InternalResponse, responseLogMaxBytes)
}

func (m *RelayMetrics) saveLog(ctx context.Context, err error, duration time.Duration, attempts []model.ChannelAttempt, channelID int, channelName string, rateMultiplier float64, apiKeyName string) {
	relayLog := m.buildRelayLog(err, duration, attempts, channelID, channelName, rateMultiplier, apiKeyName)
	state := op.RelayLogStateFailed
	if err == nil {
		state = op.RelayLogStateSuccess
	} else if errors.Is(err, context.Canceled) {
		state = op.RelayLogStateCanceled
	}
	// 生产日志只进入并发安全的内存 store，不写入 SQLite。
	op.RelayLogStoreComplete(m.ID, state, relayLog, err, m.CachedTokens, m.CacheWriteTokens)
}

// truncateLogContent 按 UTF-8 字节计数保留 content 前缀，结果绝不超过 maxBytes 且不切断码点。
// 仅当原始内容超限或遇到无效 UTF-8 时返回 truncated=true；无效序列只保留其前面的有效前缀。
func truncateLogContent(content []byte, maxBytes int) (string, bool) {
	if maxBytes <= 0 {
		return "", len(content) > 0
	}
	if len(content) <= maxBytes && utf8.Valid(content) {
		return string(content), false
	}
	offset := 0
	for offset < len(content) && offset < maxBytes {
		r, size := utf8.DecodeRune(content[offset:])
		if r == utf8.RuneError && size == 1 {
			// 无效 UTF-8 或末尾截断的多字节序列，只保留其前的有效前缀
			break
		}
		if offset+size > maxBytes {
			break
		}
		offset += size
	}
	return string(content[:offset]), true
}

// requestLogSnapshot 只保存过滤后的不可变正文。进行中日志仍指向原串，重试不修改它。
type requestLogSnapshot struct {
	body         string
	model        string
	includeUsage bool
}

func (m *RelayMetrics) requestContent() string {
	req := m.InternalRequest
	if req == nil {
		return ""
	}
	includeUsage := req.StreamOptions != nil && req.StreamOptions.IncludeUsage
	if m.requestLog.body == "" {
		data, err := json.Marshal(filterRequestForLog(req))
		if err != nil {
			return ""
		}
		m.requestLog = requestLogSnapshot{body: string(data), model: req.Model, includeUsage: includeUsage}
	}

	// 选路会改写模型，EnsureUsage 会原地打开用量选项，Responses 生图转换会记录输出格式。
	base := m.requestLog
	_, imageFormat := req.TransformerMetadata["image_output_format"]
	if req.Model == base.model && includeUsage == base.includeUsage && !imageFormat && m.ParamOverride == "" && m.ParamAppend == "" {
		return base.body
	}
	changes := make(map[string]any)
	if req.Model != base.model {
		changes["model"] = req.Model
	}
	if includeUsage != base.includeUsage {
		changes["stream_options"] = req.StreamOptions
	}
	if imageFormat {
		changes["transformer_metadata"] = req.TransformerMetadata
	}
	var override, additions map[string]any
	if m.ParamOverride != "" && json.Unmarshal([]byte(m.ParamOverride), &override) != nil ||
		m.ParamAppend != "" && json.Unmarshal([]byte(m.ParamAppend), &additions) != nil {
		return patchRequestLog(base.body, changes, nil)
	}
	maps.Copy(changes, override)
	return patchRequestLog(base.body, changes, additions)
}

// patchRequestLog 仅解码参与追加的字段；其余值（尤其 messages）直接复用原 JSON 片段。
func patchRequestLog(body string, changes, additions map[string]any) string {
	if len(changes) == 0 && len(additions) == 0 {
		return body
	}
	// 先计算保留的长度，避免覆盖掉大字段后，短日志仍占用原请求大小的缓冲区。
	var kept []string
	keptBytes := 0
	gjson.Parse(body).ForEach(func(key, value gjson.Result) bool {
		if _, replaced := changes[key.Str]; replaced {
			return true
		}
		if _, merge := additions[key.Str]; merge {
			changes[key.Str] = value.Value()
			return true
		}
		field := body[key.Index : value.Index+len(value.Raw)]
		kept = append(kept, field)
		keptBytes += len(field) + 1
		return true
	})
	mergeParamAppend(changes, additions)
	patch, err := json.Marshal(changes)
	if err != nil {
		return body
	}
	// changes 非空，去掉补丁对象的左括号后接在未变字段之后。
	var out strings.Builder
	out.Grow(keptBytes + len(patch))
	out.WriteByte('{')
	for _, field := range kept {
		out.WriteString(field)
		out.WriteByte(',')
	}
	out.Write(patch[1:])
	return out.String()
}

// filterRequestForLog 去掉 RawRequest 和图片二进制字段，避免 multipart 原始 body 或图片内容落库。
func filterRequestForLog(req *llm.Request) *llm.Request {
	if req == nil {
		return nil
	}
	filtered := *req
	filtered.RawRequest = nil
	if req.Image != nil {
		img := *req.Image
		if len(img.Images) > 0 {
			img.Images = nil
		}
		if len(img.Mask) > 0 {
			img.Mask = nil
		}
		filtered.Image = &img
	}
	return &filtered
}
