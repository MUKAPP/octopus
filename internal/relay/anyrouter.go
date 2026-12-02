package relay

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/looplj/axonhub/llm"
	"github.com/looplj/axonhub/llm/httpclient"
	"github.com/looplj/axonhub/llm/transformer"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// anyRouterGeminiOutbound 保留 Gemini cc-format 工具调用的原始 thinking 签名。
// Anthropic 适配器会删除非 Claude 签名；其他参数、缓存规划和响应转换仍交给它处理。
type anyRouterGeminiOutbound struct {
	transformer.Outbound
}

func (t *anyRouterGeminiOutbound) TransformRequest(ctx context.Context, request *llm.Request) (*httpclient.Request, error) {
	outbound, err := t.Outbound.TransformRequest(ctx, request)
	if err != nil {
		return nil, err
	}

	messagesByCall := make(map[string][]*llm.Message)
	for index := range request.Messages {
		message := &request.Messages[index]
		if message.Role != "assistant" {
			continue
		}
		for _, call := range message.ToolCalls {
			messagesByCall[call.ID] = append(messagesByCall[call.ID], message)
		}
	}
	if len(messagesByCall) == 0 {
		return outbound, nil
	}

	// 工具结果可能被库合并到其他 user 消息，按调用 ID 关联而不使用入站消息下标。
	for index, message := range gjson.GetBytes(outbound.Body, "messages").Array() {
		if message.Get("role").Str != "assistant" {
			continue
		}
		content := message.Get("content").Array()
		var source *llm.Message
		for _, block := range content {
			blockType := block.Get("type").Str
			if blockType != "tool_use" && !strings.HasSuffix(blockType, "_tool_use") {
				continue
			}
			id := block.Get("id").Str
			messages := messagesByCall[id]
			if len(messages) == 0 {
				continue
			}
			if source == nil {
				source = messages[0]
			}
			// 同一 ID 跨轮复用时逐次消费，未带签名的消息也保留其位置。
			messagesByCall[id] = messages[1:]
		}
		if source == nil {
			continue
		}
		thinking := anyRouterToolThinking(*source)
		if len(thinking) == 0 {
			continue
		}
		blocks := make([]any, 0, len(thinking)+len(content))
		blocks = append(blocks, thinking...)
		for _, block := range content {
			if block.Get("type").Str != "thinking" {
				blocks = append(blocks, json.RawMessage(block.Raw))
			}
		}
		outbound.Body, err = sjson.SetBytes(outbound.Body, fmt.Sprintf("messages.%d.content", index), blocks)
		if err != nil {
			return nil, fmt.Errorf("restore AnyRouter Gemini tool thinking: %w", err)
		}
	}
	return outbound, nil
}

func anyRouterToolThinking(message llm.Message) []any {
	items := message.ReasoningItems
	if len(items) == 0 {
		item := llm.ReasoningItem{}
		if message.ReasoningContent != nil {
			item.Content = *message.ReasoningContent
		}
		if message.ReasoningSignature != nil {
			item.Signature = *message.ReasoningSignature
		}
		items = []llm.ReasoningItem{item}
	}

	var blocks []any
	hasSignature := false
	for _, item := range items {
		if item.Content == "" && item.Signature == "" {
			continue
		}
		block := map[string]string{"type": "thinking", "thinking": item.Content}
		if item.Signature != "" {
			block["signature"] = item.Signature
			hasSignature = true
		}
		blocks = append(blocks, block)
	}
	if !hasSignature {
		return nil
	}
	return blocks
}
