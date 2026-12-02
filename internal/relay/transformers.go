package relay

import (
	"fmt"
	"strings"

	"github.com/bestruirui/octopus/internal/helper"
	dbmodel "github.com/bestruirui/octopus/internal/model"
	"github.com/looplj/axonhub/llm"
	"github.com/looplj/axonhub/llm/transformer"
	"github.com/looplj/axonhub/llm/transformer/anthropic"
	"github.com/looplj/axonhub/llm/transformer/doubao"
	"github.com/looplj/axonhub/llm/transformer/gemini"
	"github.com/looplj/axonhub/llm/transformer/openai"
	"github.com/looplj/axonhub/llm/transformer/openai/responses"
)

func newInbound(format llm.APIFormat) transformer.Inbound {
	switch format {
	case llm.APIFormatOpenAIChatCompletion:
		return openai.NewInboundTransformer()
	case llm.APIFormatOpenAIResponse:
		return &responsesInbound{Inbound: responses.NewInboundTransformer()}
	case llm.APIFormatOpenAIEmbedding:
		return openai.NewEmbeddingInboundTransformer()
	case llm.APIFormatOpenAIImageGeneration:
		return openai.NewImageGenerationInboundTransformer()
	case llm.APIFormatOpenAIImageEdit:
		return openai.NewImageEditInboundTransformer()
	case llm.APIFormatOpenAIImageVariation:
		return openai.NewImageVariationInboundTransformer()
	case llm.APIFormatAnthropicMessage:
		return anthropic.NewInboundTransformer()
	default:
		return nil
	}
}

// resolveOutboundFormat 将多协议渠道类型按目标上游模型名解析为实际出站协议。
// AnyRouter 渠道按上游模型名决定协议：
//   - `-cc-format` 后缀（优先）或 `claude` / `claude-*` -> Anthropic Messages
//   - `gemini` / `gemini-*` -> Gemini Contents
//   - 其他模型（含 `gpt-*` 等）-> OpenAI Responses
func resolveOutboundFormat(channelType llm.APIFormat, modelName string) llm.APIFormat {
	if channelType != dbmodel.ChannelTypeAnyRouter {
		return channelType
	}
	name := strings.ToLower(strings.TrimSpace(modelName))
	if strings.HasSuffix(name, "-cc-format") || name == "claude" || strings.HasPrefix(name, "claude-") {
		return llm.APIFormatAnthropicMessage
	}
	if name == "gemini" || strings.HasPrefix(name, "gemini-") {
		return llm.APIFormatGeminiContents
	}
	return llm.APIFormatOpenAIResponse
}

func newOutbound(channelType llm.APIFormat, request *llm.Request, modelName, baseURL, key string) (transformer.Outbound, error) {
	requestType := llm.RequestTypeChat
	if request != nil && request.RequestType != "" {
		requestType = request.RequestType
	}
	if modelName == "" && request != nil {
		modelName = request.Model
	}
	effectiveType := resolveOutboundFormat(channelType, modelName)

	// Gemini 不经过 NormalizeBaseURL，URL 原样拼接，不能带 "#" 标记。
	if effectiveType != llm.APIFormatGeminiContents {
		baseURL = helper.NormalizeLegacyBaseURL(baseURL)
	}

	// 将请求类型兼容性收敛到出站适配器选择处，避免 Handler 先创建适配器再用本地规则二次拦截，
	// 这样 Doubao/Gemini 在 axonhub 已经支持的 embedding/image 能力不会被项目内旧判断挡住。
	switch requestType {
	case llm.RequestTypeEmbedding:
		switch effectiveType {
		case llm.APIFormatOpenAIChatCompletion,
			llm.APIFormatOpenAIResponse,
			llm.APIFormatOpenAIEmbedding:
			return openai.NewOutboundTransformer(baseURL, key)
		case llm.APIFormatGeminiContents:
			return gemini.NewOutboundTransformer(baseURL, key)
		case dbmodel.ChannelTypeDoubao:
			return doubao.NewOutboundTransformer(baseURL, key)
		default:
			return nil, fmt.Errorf("channel type %s is not compatible with %s request", effectiveType, requestType)
		}
	case llm.RequestTypeImage:
		switch effectiveType {
		case llm.APIFormatOpenAIChatCompletion,
			llm.APIFormatOpenAIResponse,
			llm.APIFormatOpenAIImageGeneration,
			llm.APIFormatOpenAIImageEdit,
			llm.APIFormatOpenAIImageVariation:
			return openai.NewOutboundTransformer(baseURL, key)
		case llm.APIFormatGeminiContents:
			return gemini.NewOutboundTransformer(baseURL, key)
		case dbmodel.ChannelTypeDoubao:
			return doubao.NewOutboundTransformer(baseURL, key)
		default:
			return nil, fmt.Errorf("channel type %s is not compatible with %s request", effectiveType, requestType)
		}
	case llm.RequestTypeChat:
		switch effectiveType {
		case llm.APIFormatOpenAIChatCompletion:
			return openai.NewOutboundTransformer(baseURL, key)
		case llm.APIFormatOpenAIResponse:
			return responses.NewOutboundTransformer(baseURL, key)
		case llm.APIFormatAnthropicMessage:
			outbound, err := anthropic.NewOutboundTransformer(baseURL, key)
			if err != nil {
				return nil, err
			}
			name := strings.ToLower(strings.TrimSpace(modelName))
			if channelType == dbmodel.ChannelTypeAnyRouter && strings.HasPrefix(name, "gemini-") && strings.HasSuffix(name, "-cc-format") {
				return &anyRouterGeminiOutbound{Outbound: outbound}, nil
			}
			return outbound, nil
		case llm.APIFormatGeminiContents:
			return gemini.NewOutboundTransformer(baseURL, key)
		case dbmodel.ChannelTypeDoubao:
			return doubao.NewOutboundTransformer(baseURL, key)
		default:
			return nil, fmt.Errorf("channel type %s is not compatible with %s request", effectiveType, requestType)
		}
	default:
		return nil, fmt.Errorf("%s request is not supported by relay", requestType)
	}
}
