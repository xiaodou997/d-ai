package imageassets

import (
	"encoding/json"
	"fmt"
)

// PrivateTaskPayload replaces capability/upstream URLs at web read boundaries.
// The durable source payload remains internal for authenticated byte retrieval.
func PrivateTaskPayload(taskID string, raw []byte) []byte {
	var payload map[string]json.RawMessage
	if json.Unmarshal(raw, &payload) != nil {
		return nil
	}
	for _, key := range []string{"data", "assets", "items"} {
		var items []map[string]json.RawMessage
		if json.Unmarshal(payload[key], &items) != nil {
			continue
		}
		for index, item := range items {
			original := fmt.Sprintf("/runtime/v1/images/tasks/%s/assets/%d/original", taskID, index)
			preview := fmt.Sprintf("/runtime/v1/images/tasks/%s/assets/%d/preview", taskID, index)
			for _, field := range []string{"url", "original_url"} {
				item[field], _ = json.Marshal(original)
			}
			for _, field := range []string{"preview_url", "display_url"} {
				item[field], _ = json.Marshal(preview)
			}
			delete(item, "b64_json")
		}
		payload[key], _ = json.Marshal(items)
	}
	out, _ := json.Marshal(payload)
	return out
}
