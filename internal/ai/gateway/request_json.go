package gateway

import (
	"bytes"
	"io"
	"strings"

	"github.com/go-json-experiment/json/jsontext"
)

// Validate the original bytes before any rewrite or typed decode. SkipValue
// checks decoded member names in nested objects without decoding large strings
// into interface{} trees. Only the envelope reserves canonical field spellings.
func validRequestObject(body []byte) bool {
	dec := jsontext.NewDecoder(bytes.NewBuffer(body))
	start, err := dec.ReadToken()
	if err != nil || start.Kind() != '{' {
		return false
	}
	for dec.PeekKind() == '"' {
		key, err := dec.ReadToken()
		if err != nil {
			return false
		}
		name := key.String()
		switch lower := strings.ToLower(name); lower {
		case "model", "stream", "service_tier", "reasoning", "reasoning_effort", "input", "type", "metadata", "webhook_url":
			if lower != name {
				return false
			}
		}
		if dec.SkipValue() != nil {
			return false
		}
	}
	end, err := dec.ReadToken()
	if err != nil || end.Kind() != '}' {
		return false
	}
	_, err = dec.ReadToken()
	return err == io.EOF
}

const invalidRequestObject = "Expected one UTF-8 JSON object with unique field names and canonical envelope fields."
