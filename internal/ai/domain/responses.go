package domain

const ResponsesCompactPath = "/v1/responses/compact"

func IsResponsesCompactPath(path string) bool {
	return path == ResponsesCompactPath || path == "/responses/compact"
}

// IsResponsesCompactionItem identifies the context items carried into a later Responses turn.
func IsResponsesCompactionItem(kind string) bool {
	switch kind {
	case "compaction", "compaction_summary", "context_compaction":
		return true
	default:
		return false
	}
}
