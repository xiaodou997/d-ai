package formats

import (
	"encoding/json"
	"errors"
)

// Retain the original declarations for a Claude target. The Responses bridge
// recognizes specific server tools, not a client function named "web_search".
type claudeWebSearch struct {
	declarations []json.RawMessage
	choice       json.RawMessage
}

func (s *claudeWebSearch) toResponses(req *Request) (hosted json.RawMessage, force bool, err error) {
	for _, raw := range s.declarations {
		tool, _ := decodeObject(raw)
		switch getStr(tool, "type") {
		case "web_search_20250305", "web_search_20260209":
		default:
			return nil, false, errors.New("formats: unsupported Claude web search version for Responses")
		}
		if getStr(tool, "name") != "web_search" {
			return nil, false, errors.New("formats: invalid Claude web search tool name")
		}
		// Do not silently broaden a caller's domain filter, call budget,
		// allowed callers, or any future tool option. max_uses can span a
		// turn across requests; Responses max_tool_calls is per response.
		if len(tool) != 2 {
			return nil, false, errors.New("formats: cannot preserve Claude web search options on the Responses bridge")
		}
	}
	// Multiple bare declarations refer to just one Responses hosted tool.
	hosted = json.RawMessage(`{"type":"web_search"}`)
	if len(s.choice) == 0 {
		return hosted, false, nil
	}
	// The historical parser tolerates unknown choices and any named object.
	// Never let those become automatic or forced hosted execution.
	tc := req.ToolChoice
	if tc == nil {
		return nil, false, errors.New("formats: unsupported Claude tool choice for web search")
	}
	if obj, ok := decodeObject(s.choice); ok {
		for k := range obj {
			switch k {
			case "type", "name":
			case "disable_parallel_tool_use":
				if v := string(obj[k]); v != "true" && v != "false" {
					return nil, false, errors.New("formats: invalid parallel tool choice for web search")
				}
			default:
				return nil, false, errors.New("formats: unsupported Claude tool choice option for web search")
			}
		}
		if tc.Kind == ToolChoiceTool && getStr(obj, "type") != "tool" {
			return nil, false, errors.New("formats: invalid named Claude tool choice for web search")
		}
	}
	if tc.Kind != ToolChoiceTool || tc.Name != "web_search" {
		return hosted, false, nil
	}
	for _, t := range req.Tools {
		// Preserve the existing client function choice when both are present.
		if t.Name == tc.Name {
			return hosted, false, nil
		}
	}
	return hosted, true, nil
}
