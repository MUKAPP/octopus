package conversation

import "strings"

func analyzeAnthropicMessages(rawBody []byte, source, algoVer string, profile *ClientProfile) Analysis {
	doc, err := decodeJSONObject(rawBody)
	if err != nil {
		return unavailableAnalysis(source, algoVer, "invalid_json")
	}

	msgsRaw, ok := doc["messages"]
	if !ok {
		return unavailableAnalysis(source, algoVer, "missing_messages")
	}
	msgs, ok := msgsRaw.([]any)
	if !ok {
		return unavailableAnalysis(source, algoVer, "invalid_messages_type")
	}

	a := Analysis{
		Available:        true,
		Source:           source,
		AlgorithmVersion: algoVer,
		EstimatedTokens:  len(rawBody) / 4,
	}

	if sys, hasSys := doc["system"]; hasSys && sys != nil {
		if s, ok := sys.(string); ok && strings.TrimSpace(s) != "" {
			a.SystemMessages++
			a.ItemCount++
		} else if arr, ok := sys.([]any); ok && len(arr) > 0 {
			a.SystemMessages++
			a.ItemCount++
		}
	}

	inAssistantTurn := false
	inActionTurn := false
	pendingCalls := make(map[string]int)
	userEstimate := 0
	userEstimateKnown := true

	resetSegments := func() {
		inAssistantTurn = false
		inActionTurn = false
	}

	for _, rawMsg := range msgs {
		obj, ok := rawMsg.(map[string]any)
		if !ok {
			return unavailableAnalysis(source, algoVer, "invalid_message_item")
		}
		a.ItemCount++
		a.MessageCount++
		role := strings.ToLower(stringField(obj, "role"))

		switch role {
		case "user":
			resetSegments()
			switch content := obj["content"].(type) {
			case string:
				a.UserMessages++
				isHuman, known := classifyUserMessageText(content, false, nil, profile)
				if !known {
					userEstimateKnown = false
				} else if isHuman {
					userEstimate++
				}
			case []any:
				hasToolResult := false
				hasNonToolContent := false
				hasImages := false
				contentKnown := true
				var textBuf strings.Builder
				for _, blockRaw := range content {
					block, ok := blockRaw.(map[string]any)
					if !ok {
						contentKnown = false
						hasNonToolContent = true
						continue
					}
					bType := strings.ToLower(stringField(block, "type"))
					switch bType {
					case "tool_result":
						hasToolResult = true
						a.ToolResults++
						if useID := strings.TrimSpace(stringField(block, "tool_use_id")); useID != "" {
							if pendingCalls[useID] > 0 {
								pendingCalls[useID]--
								a.MatchedToolCalls++
							}
						}
					case "text":
						hasNonToolContent = true
						if textBuf.Len() > 0 {
							textBuf.WriteByte('\n')
						}
						textBuf.WriteString(stringField(block, "text"))
					case "image":
						hasNonToolContent = true
						hasImages = true
						a.HasImages = true
					default:
						hasNonToolContent = true
						contentKnown = false
					}
				}
				// 纯 tool_result 承载消息不算作人类用户消息，也不累加 userMessages。
				if hasNonToolContent || !hasToolResult {
					a.UserMessages++
					if !contentKnown {
						userEstimateKnown = false
					} else {
						isHuman, known := classifyUserMessageText(textBuf.String(), hasImages, nil, profile)
						if !known {
							userEstimateKnown = false
						} else if isHuman {
							userEstimate++
						}
					}
				}
			default:
				a.UserMessages++
				userEstimateKnown = false
			}

		case "assistant":
			a.AssistantMessages++
			hasAction := false
			hasReasoning := false
			toolUseInMsg := 0
			switch content := obj["content"].(type) {
			case string:
				if strings.TrimSpace(content) != "" {
					hasAction = true
				}
			case []any:
				for _, blockRaw := range content {
					block, ok := blockRaw.(map[string]any)
					if !ok {
						return unavailableAnalysis(source, algoVer, "invalid_assistant_block")
					}
					bType := strings.ToLower(stringField(block, "type"))
					switch bType {
					case "thinking", "redacted_thinking":
						a.ReasoningBlocks++
						hasReasoning = true
					case "tool_use":
						a.ToolCalls++
						toolUseInMsg++
						a.HasToolCalls = true
						hasAction = true
						if id := strings.TrimSpace(stringField(block, "id")); id != "" {
							pendingCalls[id]++
						}
					case "text":
						if strings.TrimSpace(stringField(block, "text")) != "" {
							hasAction = true
						}
					default:
						return unavailableAnalysis(source, algoVer, "unknown_assistant_block")
					}
				}
			}
			if toolUseInMsg > 0 {
				a.ToolCallGroups++
			}
			if hasAction || hasReasoning {
				if !inAssistantTurn {
					a.AssistantTurns++
					inAssistantTurn = true
				}
			}
			if hasAction && !inActionTurn {
				a.AssistantActionTurns++
				inActionTurn = true
			}

		default:
			return unavailableAnalysis(source, algoVer, "unknown_message_role")
		}
	}

	a.UserInputEstimate = finalizeUserEstimate(userEstimate, userEstimateKnown)
	a.HasHistory = a.AssistantTurns > 0 || a.ToolCalls > 0 || a.UserMessages > 1
	return a
}
