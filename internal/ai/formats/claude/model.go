package claude

import (
	"bytes"
	"encoding/json"
	"strings"
)

// IsAdaptiveOnlyModel recognizes exact upstream model identifiers, including
// the documented Bedrock global identifiers. Do not infer this from a public
// route alias, a substring, or a different provider's family name.
func IsAdaptiveOnlyModel(model string) bool {
	switch strings.ToLower(strings.TrimSpace(model)) {
	case "claude-opus-5-6", "claude-sonnet-5-6",
		"global.anthropic.claude-opus-5-6", "global.anthropic.claude-sonnet-5-6":
		return true
	default:
		return false
	}
}

// OmitNullSamplingFields removes only explicit null sampling parameters for
// Claude 5.6. Explicit numbers still reach the provider for validation.
func OmitNullSamplingFields(body []byte, upstreamModel string) ([]byte, error) {
	if !IsAdaptiveOnlyModel(upstreamModel) {
		return body, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		return nil, err
	}
	changed := false
	for _, key := range []string{"temperature", "top_p", "top_k"} {
		if bytes.Equal(bytes.TrimSpace(fields[key]), []byte("null")) {
			delete(fields, key)
			changed = true
		}
	}
	if !changed {
		return body, nil
	}
	return json.Marshal(fields)
}
