package serving

import (
	"encoding/json"
	"strings"

	"xiaodou/dai/internal/ai/domain"
)

// streamChunkStartsToken identifies the first semantic output event. Protocol
// preambles, usage-only frames and terminal markers are deliberately ignored.
// This is the TTFT milestone; first response byte is tracked independently.
func streamChunkStartsToken(data, eventType string, protocol domain.UpstreamProtocol) bool {
	trimmed := strings.TrimSpace(data)
	if trimmed == "" || trimmed == "[DONE]" {
		return false
	}
	var payload map[string]any
	if json.Unmarshal([]byte(trimmed), &payload) != nil {
		return false
	}
	if eventType == "" {
		if value, ok := payload["type"].(string); ok {
			eventType = value
		}
	}
	if strings.Contains(strings.ToLower(eventType), "usage") || strings.Contains(strings.ToLower(eventType), "completed") || strings.Contains(strings.ToLower(eventType), "done") {
		return false
	}
	switch protocol {
	case domain.ProtocolAnthropicMessages:
		switch eventType {
		case "ping", "message_start", "keepalive":
			return false
		case "content_block_start":
			block, _ := payload["content_block"].(map[string]any)
			switch block["type"] {
			case "tool_use", "server_tool_use", "redacted_thinking":
				return true
			}
		}
		return hasNestedText(payload, "text", "thinking", "partial_json", "input_json", "signature")
	case domain.ProtocolOpenAIResponses:
		// A preamble can echo instructions or include descriptive text. It
		// must not commit the stream before the first generated output.
		switch eventType {
		case "response.created", "response.queued", "response.in_progress", "response.metadata",
			"codex.rate_limits", "codex.response.metadata", "keepalive":
			return false
		}
		if eventType == "response.output_item.added" {
			item, _ := payload["item"].(map[string]any)
			if item["type"] == "function_call" || item["type"] == "custom_tool_call" {
				return true
			}
		}
		return hasNestedText(payload, "delta", "text", "output_text", "refusal")
	case domain.ProtocolGeminiGenerate:
		return hasNestedText(payload, "text", "functionCall", "function_call")
	default:
		// OpenAI Chat Completions and compatible streams: usage-only chunks have
		// no choices; content/tool-call deltas are the first token milestone.
		choices, ok := payload["choices"].([]any)
		if !ok || len(choices) == 0 {
			return false
		}
		return hasNestedText(choices, "content", "refusal", "reasoning_content", "reasoning", "tool_calls", "function_call", "audio")
	}
}

func hasNestedText(value any, keys ...string) bool {
	allowed := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		allowed[key] = struct{}{}
	}
	var walk func(any) bool
	walk = func(node any) bool {
		switch value := node.(type) {
		case map[string]any:
			for key, child := range value {
				if _, ok := allowed[key]; ok {
					switch v := child.(type) {
					case string:
						if strings.TrimSpace(v) != "" {
							return true
						}
					case []any:
						if len(v) > 0 {
							return true
						}
					case map[string]any:
						if len(v) > 0 && (key == "function_call" || key == "audio" || walk(v)) {
							return true
						}
					}
				}
				if walk(child) {
					return true
				}
			}
		case []any:
			for _, child := range value {
				if walk(child) {
					return true
				}
			}
		}
		return false
	}
	return walk(value)
}
