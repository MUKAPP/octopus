package relay

import (
	"cmp"
	"math"
	"strconv"
	"sync"

	"github.com/looplj/axonhub/llm"
	"github.com/samber/lo"
	"github.com/tidwall/gjson"
)

// These pointers describe fields actually received from the upstream, including explicit
// zeroes. Normalized llm details can drop zero fields or synthesize absent details.
// The collector belongs to one attempt, so late frames never affect a subsequent attempt.
type relayUsageMetadata struct {
	Present           bool
	InputToken        *int64
	OutputToken       *int64
	CacheReadToken    *int64
	CacheWriteToken   *int64
	CacheWrite5mToken *int64
	CacheWrite1hToken *int64
	ReasoningToken    *int64
}

type relayUsageCollector struct {
	mu    sync.Mutex
	value relayUsageMetadata
}

func rawUsageInt(usage gjson.Result, path string) *int64 {
	value := usage.Get(path)
	if value.Type != gjson.Number {
		return nil
	}
	count, err := strconv.ParseInt(value.Raw, 10, 64)
	if err != nil || count < 0 {
		return nil
	}
	return &count
}

// extractRawUsageMetadata reads only documented usage locations of the active outbound
// protocol. It never searches arbitrary response content, tool results or converted bodies.
func extractRawUsageMetadata(data []byte, format llm.APIFormat) relayUsageMetadata {
	var out relayUsageMetadata
	var usage gjson.Result
	switch format {
	case llm.APIFormatAnthropicMessage:
		usage = gjson.GetBytes(data, "message.usage")
		if !usage.IsObject() {
			usage = gjson.GetBytes(data, "usage")
		}
	case llm.APIFormatOpenAIResponse, llm.APIFormatOpenAIResponseCompact:
		usage = gjson.GetBytes(data, "response.usage")
		if !usage.IsObject() {
			usage = gjson.GetBytes(data, "usage")
		}
	case llm.APIFormatGeminiContents:
		usage = gjson.GetBytes(data, "usageMetadata")
	case llm.APIFormatOpenAIChatCompletion, llm.APIFormatOpenAIEmbedding,
		llm.APIFormatOpenAIImageGeneration, llm.APIFormatOpenAIImageEdit, llm.APIFormatOpenAIImageVariation:
		usage = gjson.GetBytes(data, "usage")
	default:
		return out
	}
	if !usage.IsObject() {
		return out
	}
	totalField := "total_tokens"
	switch format {
	case llm.APIFormatAnthropicMessage:
		out.InputToken = rawUsageInt(usage, "input_tokens")
		out.OutputToken = rawUsageInt(usage, "output_tokens")
		out.CacheReadToken = rawUsageInt(usage, "cache_read_input_tokens")
		out.CacheWriteToken = rawUsageInt(usage, "cache_creation_input_tokens")
		out.CacheWrite5mToken = rawUsageInt(usage, "cache_creation.ephemeral_5m_input_tokens")
		out.CacheWrite1hToken = rawUsageInt(usage, "cache_creation.ephemeral_1h_input_tokens")
		// Moonshot's Anthropic endpoint reports cache reads through cached_tokens.
		if cached := rawUsageInt(usage, "cached_tokens"); cached != nil {
			if out.CacheReadToken == nil || *cached > 0 && (out.CacheWriteToken == nil || *out.CacheWriteToken == 0) {
				out.CacheReadToken = cached
			}
		}
		// Anthropic has no reasoning-token count field. Its converter's empty details are not evidence.
	case llm.APIFormatGeminiContents:
		totalField = "totalTokenCount"
		out.InputToken = rawUsageInt(usage, "promptTokenCount")
		out.OutputToken = rawUsageInt(usage, "candidatesTokenCount")
		out.CacheReadToken = rawUsageInt(usage, "cachedContentTokenCount")
		out.ReasoningToken = rawUsageInt(usage, "thoughtsTokenCount")
	case llm.APIFormatOpenAIResponse, llm.APIFormatOpenAIResponseCompact:
		out.InputToken = rawUsageInt(usage, "input_tokens")
		out.OutputToken = rawUsageInt(usage, "output_tokens")
		out.CacheReadToken = rawUsageInt(usage, "input_tokens_details.cached_tokens")
		out.CacheWriteToken = rawUsageInt(usage, "input_tokens_details.cache_write_tokens")
		out.ReasoningToken = rawUsageInt(usage, "output_tokens_details.reasoning_tokens")
	default:
		out.InputToken = rawUsageInt(usage, "prompt_tokens")
		out.OutputToken = rawUsageInt(usage, "completion_tokens")
		out.CacheReadToken = rawUsageInt(usage, "prompt_tokens_details.cached_tokens")
		out.CacheWriteToken = rawUsageInt(usage, "prompt_tokens_details.write_cached_tokens")
		out.ReasoningToken = rawUsageInt(usage, "completion_tokens_details.reasoning_tokens")
		if cached := rawUsageInt(usage, "cached_tokens"); cached != nil {
			if out.CacheReadToken == nil || *out.CacheReadToken == 0 && *cached > 0 {
				out.CacheReadToken = cached
			}
		}
		// The OpenAI outbound adapter also handles image responses, whose usage fields use input/output names.
		if out.InputToken == nil {
			out.InputToken = rawUsageInt(usage, "input_tokens")
		}
		if out.OutputToken == nil {
			out.OutputToken = rawUsageInt(usage, "output_tokens")
		}
		if out.CacheReadToken == nil {
			out.CacheReadToken = rawUsageInt(usage, "input_tokens_details.cached_tokens")
		}
		if out.ReasoningToken == nil {
			out.ReasoningToken = rawUsageInt(usage, "output_tokens_details.reasoning_tokens")
		}
	}
	out.Present = out.InputToken != nil || out.OutputToken != nil || rawUsageInt(usage, totalField) != nil ||
		format == llm.APIFormatGeminiContents && out.ReasoningToken != nil ||
		format == llm.APIFormatAnthropicMessage && (out.CacheReadToken != nil || out.CacheWriteToken != nil)
	return out
}

// Normalize only after merging raw frames. No field comes from the rewritten client response.
func (u relayUsageMetadata) billingUsage(format llm.APIFormat) *llm.Usage {
	if !u.Present {
		return nil
	}
	input, output := lo.FromPtr(u.InputToken), lo.FromPtr(u.OutputToken)
	details := &llm.PromptTokensDetails{
		CachedTokens:           lo.FromPtr(u.CacheReadToken),
		WriteCachedTokens:      lo.FromPtr(u.CacheWriteToken),
		WriteCached5MinTokens:  lo.FromPtr(u.CacheWrite5mToken),
		WriteCached1HourTokens: lo.FromPtr(u.CacheWrite1hToken),
	}
	switch format {
	case llm.APIFormatAnthropicMessage:
		// Anthropic excludes cache reads and writes from input_tokens.
		if input > math.MaxInt64-details.CachedTokens-details.WriteCachedTokens {
			return nil
		}
		input += details.CachedTokens + details.WriteCachedTokens
	case llm.APIFormatGeminiContents:
		// Unlike OpenAI, Gemini excludes thinking tokens from the candidate count.
		thoughts := lo.FromPtr(u.ReasoningToken)
		if output > math.MaxInt64-thoughts {
			return nil
		}
		output += thoughts
	}
	return &llm.Usage{PromptTokens: input, CompletionTokens: output, PromptTokensDetails: details}
}

func (ra *relayAttempt) recordUsageMetadata(data []byte) {
	value := extractRawUsageMetadata(data, ra.outAdapter.APIFormat())
	if value == (relayUsageMetadata{}) {
		return
	}
	ra.usageMetadata.mu.Lock()
	defer ra.usageMetadata.mu.Unlock()
	// Streaming usage is cumulative/partial: update provided fields, retain earlier fields
	// omitted by later frames (e.g. Anthropic message_start input and message_delta output).
	u := &ra.usageMetadata.value
	u.Present = u.Present || value.Present
	u.InputToken = cmp.Or(value.InputToken, u.InputToken)
	u.OutputToken = cmp.Or(value.OutputToken, u.OutputToken)
	u.CacheReadToken = cmp.Or(value.CacheReadToken, u.CacheReadToken)
	u.CacheWriteToken = cmp.Or(value.CacheWriteToken, u.CacheWriteToken)
	u.CacheWrite5mToken = cmp.Or(value.CacheWrite5mToken, u.CacheWrite5mToken)
	u.CacheWrite1hToken = cmp.Or(value.CacheWrite1hToken, u.CacheWrite1hToken)
	u.ReasoningToken = cmp.Or(value.ReasoningToken, u.ReasoningToken)
}

func (ra *relayAttempt) snapshotUsageMetadata() relayUsageMetadata {
	ra.usageMetadata.mu.Lock()
	defer ra.usageMetadata.mu.Unlock()
	return ra.usageMetadata.value
}
