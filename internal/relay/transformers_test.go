package relay

import (
	"context"
	"testing"

	dbmodel "github.com/bestruirui/octopus/internal/model"
	"github.com/looplj/axonhub/llm"
	"github.com/looplj/axonhub/llm/httpclient"
)

func TestNewOutboundKeepsExistingVersionPath(t *testing.T) {
	// 腾讯 codebuddy 渠道：base URL 自带 /v2，必须请求 /v2/chat/completions 而不是 /v2/v1/chat/completions。
	out, err := newOutbound(llm.APIFormatOpenAIChatCompletion, chatRequest("hy3"), "hy3", "https://copilot.tencent.com/v2", "ck_test")
	if err != nil {
		t.Fatalf("newOutbound: %v", err)
	}

	req, err := out.TransformRequest(context.Background(), chatRequest("hy3"))
	if err != nil {
		t.Fatalf("TransformRequest: %v", err)
	}
	if got, want := req.URL, "https://copilot.tencent.com/v2/chat/completions"; got != want {
		t.Errorf("URL = %q, want %q", got, want)
	}
}

func TestNewOutboundV1BaseURLUnchanged(t *testing.T) {
	out, err := newOutbound(llm.APIFormatOpenAIChatCompletion, chatRequest("gpt-4o"), "gpt-4o", "https://api.openai.com/v1", "sk_test")
	if err != nil {
		t.Fatalf("newOutbound: %v", err)
	}

	req, err := out.TransformRequest(context.Background(), chatRequest("gpt-4o"))
	if err != nil {
		t.Fatalf("TransformRequest: %v", err)
	}
	if got, want := req.URL, "https://api.openai.com/v1/chat/completions"; got != want {
		t.Errorf("URL = %q, want %q", got, want)
	}
}

func TestNewOutboundAnyRouterRoutesByModel(t *testing.T) {
	cases := []struct {
		name           string
		requestModel   string
		upstreamModel  string
		wantFormat     llm.APIFormat
		wantURL        string
		wantAuthHeader string
		wantAuthType   string
	}{
		{
			name:           "claude_haiku",
			requestModel:   "alias-fast",
			upstreamModel:  "claude-3-5-haiku-20241022",
			wantFormat:     llm.APIFormatAnthropicMessage,
			wantURL:        "https://anyrouter.top/v1/messages",
			wantAuthHeader: "X-API-Key",
			wantAuthType:   httpclient.AuthTypeAPIKey,
		},
		{
			name:           "claude_fable",
			requestModel:   "claude-fable-5-2",
			upstreamModel:  "claude-fable-5-2",
			wantFormat:     llm.APIFormatAnthropicMessage,
			wantURL:        "https://anyrouter.top/v1/messages",
			wantAuthHeader: "X-API-Key",
			wantAuthType:   httpclient.AuthTypeAPIKey,
		},
		{
			name:           "claude_opus_4_7",
			requestModel:   "claude-opus-4-7",
			upstreamModel:  "claude-opus-4-7",
			wantFormat:     llm.APIFormatAnthropicMessage,
			wantURL:        "https://anyrouter.top/v1/messages",
			wantAuthHeader: "X-API-Key",
			wantAuthType:   httpclient.AuthTypeAPIKey,
		},
		{
			name:           "gpt_cc_format_override",
			requestModel:   "gpt-6-astra-cc-format",
			upstreamModel:  "gpt-6-astra-cc-format",
			wantFormat:     llm.APIFormatAnthropicMessage,
			wantURL:        "https://anyrouter.top/v1/messages",
			wantAuthHeader: "X-API-Key",
			wantAuthType:   httpclient.AuthTypeAPIKey,
		},
		{
			name:           "cc_format_case_insensitive",
			requestModel:   "alias-cc",
			upstreamModel:  " GPT-6-Astra-CC-Format ",
			wantFormat:     llm.APIFormatAnthropicMessage,
			wantURL:        "https://anyrouter.top/v1/messages",
			wantAuthHeader: "X-API-Key",
			wantAuthType:   httpclient.AuthTypeAPIKey,
		},
		{
			name:           "gemini_2_5_pro",
			requestModel:   "alias-gemini",
			upstreamModel:  "gemini-2.5-pro",
			wantFormat:     llm.APIFormatGeminiContents,
			wantURL:        "https://anyrouter.top/v1beta/models/gemini-2.5-pro:generateContent",
			wantAuthHeader: "x-goog-api-key",
			wantAuthType:   httpclient.AuthTypeAPIKey,
		},
		{
			name:           "gemini_4_neon",
			requestModel:   "gemini-4-neon",
			upstreamModel:  "gemini-4-neon",
			wantFormat:     llm.APIFormatGeminiContents,
			wantURL:        "https://anyrouter.top/v1beta/models/gemini-4-neon:generateContent",
			wantAuthHeader: "x-goog-api-key",
			wantAuthType:   httpclient.AuthTypeAPIKey,
		},
		{
			name:           "gpt_5_codex",
			requestModel:   "gpt-5-codex",
			upstreamModel:  "gpt-5-codex",
			wantFormat:     llm.APIFormatOpenAIResponse,
			wantURL:        "https://anyrouter.top/v1/responses",
			wantAuthHeader: "",
			wantAuthType:   httpclient.AuthTypeBearer,
		},
		{
			name:           "gpt_6_astra",
			requestModel:   "gpt-6-astra",
			upstreamModel:  "gpt-6-astra",
			wantFormat:     llm.APIFormatOpenAIResponse,
			wantURL:        "https://anyrouter.top/v1/responses",
			wantAuthHeader: "",
			wantAuthType:   httpclient.AuthTypeBearer,
		},
		{
			name:           "gpt_6_1_sol",
			requestModel:   "gpt-6.1-sol",
			upstreamModel:  "gpt-6.1-sol",
			wantFormat:     llm.APIFormatOpenAIResponse,
			wantURL:        "https://anyrouter.top/v1/responses",
			wantAuthHeader: "",
			wantAuthType:   httpclient.AuthTypeBearer,
		},
		{
			name:           "unknown_prefix_defaults_to_responses",
			requestModel:   "custom-model-v1",
			upstreamModel:  "custom-model-v1",
			wantFormat:     llm.APIFormatOpenAIResponse,
			wantURL:        "https://anyrouter.top/v1/responses",
			wantAuthHeader: "",
			wantAuthType:   httpclient.AuthTypeBearer,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			inReq := chatRequest(tc.requestModel)
			out, err := newOutbound(dbmodel.ChannelTypeAnyRouter, inReq, tc.upstreamModel, "https://anyrouter.top", "sk-test")
			if err != nil {
				t.Fatalf("newOutbound: %v", err)
			}
			if got := out.APIFormat(); got != tc.wantFormat {
				t.Fatalf("APIFormat = %q, want %q", got, tc.wantFormat)
			}

			transformReq := chatRequest(tc.upstreamModel)
			httpReq, err := out.TransformRequest(context.Background(), transformReq)
			if err != nil {
				t.Fatalf("TransformRequest: %v", err)
			}
			if httpReq.URL != tc.wantURL {
				t.Errorf("URL = %q, want %q", httpReq.URL, tc.wantURL)
			}
			if httpReq.Auth == nil {
				t.Fatal("Auth is nil")
			}
			if httpReq.Auth.Type != tc.wantAuthType {
				t.Errorf("Auth.Type = %q, want %q", httpReq.Auth.Type, tc.wantAuthType)
			}
			if httpReq.Auth.HeaderKey != tc.wantAuthHeader {
				t.Errorf("Auth.HeaderKey = %q, want %q", httpReq.Auth.HeaderKey, tc.wantAuthHeader)
			}
		})
	}
}

func TestAnyRouterModelNameExtractionUsesResolvedOutboundFormat(t *testing.T) {
	channel := &dbmodel.Channel{Type: dbmodel.ChannelTypeAnyRouter}

	t.Run("gemini_request_and_response", func(t *testing.T) {
		out, err := newOutbound(channel.Type, chatRequest("gemini-4-neon"), "gemini-4-neon", "https://anyrouter.top", "sk-test")
		if err != nil {
			t.Fatalf("newOutbound: %v", err)
		}
		attempt := &relayAttempt{
			relayRun:   &relayRun{metrics: &RelayMetrics{}},
			outAdapter: out,
			channel:    channel,
		}
		httpReq, err := out.TransformRequest(context.Background(), chatRequest("gemini-4-neon"))
		if err != nil {
			t.Fatalf("TransformRequest: %v", err)
		}
		if got := extractUpstreamModelName(httpReq, attempt.outboundFormat()); got != "gemini-4-neon" {
			t.Errorf("upstream model = %q, want gemini-4-neon", got)
		}
		attempt.recordResponseModelName([]byte(`{"modelVersion":"gemini-4-neon-001"}`), false)
		if attempt.responseModelName != "gemini-4-neon-001" {
			t.Errorf("response model = %q, want gemini-4-neon-001", attempt.responseModelName)
		}
	})

	t.Run("anthropic_streaming_response", func(t *testing.T) {
		out, err := newOutbound(channel.Type, chatRequest("gpt-6-astra-cc-format"), "gpt-6-astra-cc-format", "https://anyrouter.top", "sk-test")
		if err != nil {
			t.Fatalf("newOutbound: %v", err)
		}
		attempt := &relayAttempt{
			relayRun:   &relayRun{metrics: &RelayMetrics{}},
			outAdapter: out,
			channel:    channel,
		}
		attempt.recordResponseModelName([]byte(`{"type":"message_start","message":{"model":"gpt-6-astra-cc-format"}}`), true)
		if attempt.responseModelName != "gpt-6-astra-cc-format" {
			t.Errorf("response model = %q, want gpt-6-astra-cc-format", attempt.responseModelName)
		}
	})

	t.Run("responses_streaming_response", func(t *testing.T) {
		out, err := newOutbound(channel.Type, chatRequest("gpt-6.1-sol"), "gpt-6.1-sol", "https://anyrouter.top", "sk-test")
		if err != nil {
			t.Fatalf("newOutbound: %v", err)
		}
		attempt := &relayAttempt{
			relayRun:   &relayRun{metrics: &RelayMetrics{}},
			outAdapter: out,
			channel:    channel,
		}
		attempt.recordResponseModelName([]byte(`{"type":"response.created","response":{"model":"gpt-6.1-sol"}}`), true)
		if attempt.responseModelName != "gpt-6.1-sol" {
			t.Errorf("response model = %q, want gpt-6.1-sol", attempt.responseModelName)
		}
	})
}

func chatRequest(model string) *llm.Request {
	text := "hi"
	return &llm.Request{
		Model: model,
		Messages: []llm.Message{{
			Role:    "user",
			Content: llm.MessageContent{Content: &text},
		}},
	}
}
