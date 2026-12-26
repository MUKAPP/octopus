package conversation

import "strings"

func analyzeResponses(rawBody []byte, source, algoVer string, profile *ClientProfile) Analysis {
	doc, err := decodeJSONObject(rawBody)
	if err != nil {
		return unavailableAnalysis(source, algoVer, "invalid_json")
	}

	inputRaw, hasInput := doc["input"]
	if !hasInput {
		return unavailableAnalysis(source, algoVer, "missing_input")
	}

	a := Analysis{
		Available:        true,
		Source:           source,
		AlgorithmVersion: algoVer,
		EstimatedTokens:  len(rawBody) / 4,
	}

	if prevID := strings.TrimSpace(stringField(doc, "previous_response_id")); prevID != "" {
		if arr, ok := inputRaw.([]any); !ok || !responsesHasHistoryItems(arr) {
			return unavailableAnalysis(source, algoVer, "incremental_history_incomplete")
		}
	}

	switch tv := inputRaw.(type) {
	case string:
		a.ItemCount = 1
		a.MessageCount = 1
		a.UserMessages = 1
		isHuman, known := classifyUserMessageText(tv, false, nil, profile)
		if known {
			v := 0
			if isHuman {
				v = 1
			}
			a.UserInputEstimate = &v
		}
		a.HasHistory = false
		return a
	case []any:
		return scanResponsesItems(tv, a, source, algoVer, profile)
	default:
		return unavailableAnalysis(source, algoVer, "invalid_input_type")
	}
}

func responsesHasHistoryItems(items []any) bool {
	for _, item := range items {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		itemType := strings.ToLower(stringField(obj, "type"))
		role := strings.ToLower(stringField(obj, "role"))
		if role == "assistant" || itemType == "function_call" || itemType == "custom_tool_call" || itemType == "reasoning" {
			return true
		}
	}
	return false
}

func scanResponsesItems(items []any, a Analysis, source, algoVer string, profile *ClientProfile) Analysis {
	inAssistantTurn := false
	inActionTurn := false
	inToolCallGroup := false
	pendingCalls := make(map[string]int)
	userEstimate := 0
	userEstimateKnown := true

	resetSegments := func() {
		inAssistantTurn = false
		inActionTurn = false
		inToolCallGroup = false
	}

	for _, rawItem := range items {
		obj, ok := rawItem.(map[string]any)
		if !ok {
			return unavailableAnalysis(source, algoVer, "invalid_input_item")
		}
		a.ItemCount++
		itemType := strings.ToLower(stringField(obj, "type"))
		if itemType == "" && stringField(obj, "role") != "" {
			itemType = "message"
		}

		switch itemType {
		case "message":
			a.MessageCount++
			role := strings.ToLower(stringField(obj, "role"))
			switch role {
			case "developer":
				a.DeveloperMessages++
				resetSegments()
			case "system":
				a.SystemMessages++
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
				if !inAssistantTurn {
					a.AssistantTurns++
					inAssistantTurn = true
				}
				if !inActionTurn {
					a.AssistantActionTurns++
					inActionTurn = true
				}
				inToolCallGroup = false
			default:
				return unavailableAnalysis(source, algoVer, "unknown_message_role")
			}

		case "reasoning":
			a.ReasoningBlocks++
			if !inAssistantTurn {
				a.AssistantTurns++
				inAssistantTurn = true
			}
			// reasoning 不改变动作段状态，也不开启工具调用组。
			inToolCallGroup = false

		case "function_call", "custom_tool_call":
			a.ToolCalls++
			a.HasToolCalls = true
			if callID := strings.TrimSpace(stringField(obj, "call_id")); callID != "" {
				pendingCalls[callID]++
			}
			if !inAssistantTurn {
				a.AssistantTurns++
				inAssistantTurn = true
			}
			if !inActionTurn {
				a.AssistantActionTurns++
				inActionTurn = true
			}
			if !inToolCallGroup {
				a.ToolCallGroups++
				inToolCallGroup = true
			}

		case "function_call_output", "custom_tool_call_output":
			a.ToolResults++
			if callID := strings.TrimSpace(stringField(obj, "call_id")); callID != "" {
				if pendingCalls[callID] > 0 {
					pendingCalls[callID]--
					a.MatchedToolCalls++
				}
			}
			resetSegments()

		default:
			if itemType == "" {
				itemType = "empty"
			}
			return unavailableAnalysis(source, algoVer, "unknown_item_type:"+itemType)
		}
	}

	a.UserInputEstimate = finalizeUserEstimate(userEstimate, userEstimateKnown)
	a.HasHistory = a.AssistantTurns > 0 || a.ToolCalls > 0 || a.UserMessages > 1
	return a
}
