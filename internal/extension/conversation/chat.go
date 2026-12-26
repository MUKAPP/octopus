package conversation

import "strings"

func analyzeChatCompletions(rawBody []byte, source, algoVer string, profile *ClientProfile) Analysis {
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
		case "system":
			a.SystemMessages++
			resetSegments()
		case "developer":
			a.DeveloperMessages++
			resetSegments()
		case "user":
			a.UserMessages++
			text, hasImages, contentKnown := inspectUserContent(obj["content"])
			if hasImages {
				a.HasImages = true
			}
			if !contentKnown {
				userEstimateKnown = false
			} else {
				var meta map[string]any
				if m, ok := obj["metadata"].(map[string]any); ok {
					meta = m
				}
				isHuman, known := classifyUserMessageText(text, hasImages, meta, profile)
				if !known {
					userEstimateKnown = false
				} else if isHuman {
					userEstimate++
				}
			}
			resetSegments()

		case "assistant":
			a.AssistantMessages++
			hasReasoning := strings.TrimSpace(stringField(obj, "reasoning_content")) != "" ||
				strings.TrimSpace(stringField(obj, "reasoning")) != ""
			if hasReasoning {
				a.ReasoningBlocks++
			}
			toolCallCount := 0
			if tcs, ok := obj["tool_calls"].([]any); ok && len(tcs) > 0 {
				toolCallCount = len(tcs)
				a.ToolCalls += toolCallCount
				a.ToolCallGroups++
				a.HasToolCalls = true
				for _, tcRaw := range tcs {
					if tc, ok := tcRaw.(map[string]any); ok {
						if id := strings.TrimSpace(stringField(tc, "id")); id != "" {
							pendingCalls[id]++
						}
					}
				}
			}
			text, hasImages, _ := inspectUserContent(obj["content"])
			if hasImages {
				a.HasImages = true
			}
			hasAction := strings.TrimSpace(text) != "" || toolCallCount > 0 || hasImages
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

		case "tool", "function":
			a.ToolResults++
			if callID := strings.TrimSpace(stringField(obj, "tool_call_id")); callID != "" {
				if pendingCalls[callID] > 0 {
					pendingCalls[callID]--
					a.MatchedToolCalls++
				}
			}
			resetSegments()

		default:
			return unavailableAnalysis(source, algoVer, "unknown_message_role")
		}
	}

	a.UserInputEstimate = finalizeUserEstimate(userEstimate, userEstimateKnown)
	a.HasHistory = a.AssistantTurns > 0 || a.ToolCalls > 0 || a.UserMessages > 1
	return a
}
