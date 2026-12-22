package formats

import (
	"testing"
	"xiaodou/dai/internal/ai/domain"
)

func TestReportedUsagePresenceAndProtocolSemantics(t *testing.T) {
	for _, tc := range []struct {
		name, body                      string
		protocol                        domain.UpstreamProtocol
		reported                        bool
		input, output, cache, reasoning int
	}{
		{"absent", `{}`, domain.ProtocolOpenAIResponses, false, 0, 0, 0, 0},
		{"null", `{"usage":null}`, domain.ProtocolOpenAIResponses, false, 0, 0, 0, 0},
		{"empty", `{"usage":{}}`, domain.ProtocolOpenAIResponses, false, 0, 0, 0, 0},
		{"zero", `{"response":{"usage":{"input_tokens":0,"output_tokens":0}}}`, domain.ProtocolOpenAIResponses, true, 0, 0, 0, 0},
		{"partial", `{"usage":{"output_tokens":2}}`, domain.ProtocolOpenAIResponses, true, 0, 2, 0, 0},
		{"invalid", `{"usage":{"input_tokens":-1,"output_tokens":2.5}}`, domain.ProtocolOpenAIResponses, false, 0, 0, 0, 0},
		{"responses_failed", `{"response":{"status":"failed","usage":{"input_tokens":9,"output_tokens":2,"input_tokens_details":{"cached_tokens":4},"output_tokens_details":{"reasoning_tokens":1}}}}`, domain.ProtocolOpenAIResponses, true, 9, 2, 4, 1},
		{"chat", `{"usage":{"prompt_tokens":9,"completion_tokens":2}}`, domain.ProtocolOpenAIChat, true, 9, 2, 0, 0},
		{"embedding_total", `{"usage":{"total_tokens":9}}`, domain.ProtocolOpenAIEmbeddings, true, 9, 0, 0, 0},
		{"anthropic", `{"message":{"usage":{"input_tokens":9,"output_tokens":2,"cache_read_input_tokens":4,"cache_creation_input_tokens":3}}}`, domain.ProtocolAnthropicMessages, true, 16, 2, 4, 0},
		{"gemini", `{"usageMetadata":{"promptTokenCount":9,"candidatesTokenCount":2,"thoughtsTokenCount":3,"cachedContentTokenCount":4}}`, domain.ProtocolGeminiGenerate, true, 9, 5, 4, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := ObserveUsage(domain.UsageEvidence{}, []byte(tc.body), "json", tc.protocol)
			u := e.Tokens()
			if e.Reported() != tc.reported || u.PromptTokens != tc.input || u.CompletionTokens != tc.output || u.CacheReadTokens != tc.cache || u.ReasoningTokens != tc.reasoning {
				t.Fatalf("evidence=%+v tokens=%+v", e, u)
			}
		})
	}
}

func TestReportedUsageSnapshotsDoNotAccumulateOrInvent(t *testing.T) {
	p := domain.ProtocolOpenAIResponses
	e := ObserveUsage(domain.UsageEvidence{}, []byte(`{"usage":{"input_tokens":100,"output_tokens":10}}`), "response.in_progress", p)
	e = ObserveUsage(e, []byte(`{"response":{"usage":{"input_tokens":80,"output_tokens":5}}}`), "response.completed", p)
	e = ObserveUsage(e, []byte(`{"response":{"usage":{"input_tokens":80,"output_tokens":5}}}`), "response.completed", p)
	if got := e.Tokens(); got.PromptTokens != 80 || got.CompletionTokens != 5 {
		t.Fatalf("duplicate terminal: %+v", got)
	}
	e = ObserveUsage(e, []byte(`{"response":{"usage":{"input_tokens":0,"output_tokens":0}}}`), "response.failed", p)
	if !e.IgnoredZeroTerminal || e.Tokens().PromptTokens != 80 {
		t.Fatalf("zero terminal erased prior usage: %+v", e)
	}
	e = ObserveUsage(e, []byte(`{"response":{"usage":{"output_tokens":7}}}`), "response.failed", p)
	if got := e.Tokens(); got.PromptTokens != 0 || got.CompletionTokens != 7 {
		t.Fatalf("terminal must replace whole Responses snapshot: %+v", got)
	}
	claude := ObserveUsage(domain.UsageEvidence{}, []byte(`{"message":{"usage":{"input_tokens":5,"output_tokens":0,"cache_read_input_tokens":3}}}`), "message_start", domain.ProtocolAnthropicMessages)
	claude = ObserveUsage(claude, []byte(`{"usage":{"output_tokens":4}}`), "message_delta", domain.ProtocolAnthropicMessages)
	if got := claude.Tokens(); got.PromptTokens != 8 || got.CompletionTokens != 4 {
		t.Fatalf("split usage: %+v", got)
	}
}

func TestResponsesTierReceiptIsAuthoritativeAndIndependentOfUsage(t *testing.T) {
	p := domain.ProtocolOpenAIResponses
	e := ObserveUsage(domain.UsageEvidence{}, []byte(`{"type":"response.created","response":{"service_tier":"ultrafast"}}`), "", p)
	if e.ReportedServiceTier != "" {
		t.Fatal("preamble trusted as a receipt")
	}
	e = ObserveUsage(e, []byte(`{"type":"response.output_text.delta","delta":"ultrafast","service_tier":"ultrafast"}`), "", p)
	e = ObserveUsage(e, []byte(`{"type":"response.completed","response":{"service_tier":"default","usage":{"input_tokens":5}}}`), "", p)
	if e.ReportedServiceTier != "default" || e.Tokens().PromptTokens != 5 {
		t.Fatalf("terminal receipt %+v", e)
	}
	e = ObserveUsage(domain.UsageEvidence{}, []byte(`{"service_tier":"priority","output":[]}`), "json", p)
	if e.ReportedServiceTier != "priority" || e.Reported() {
		t.Fatal("tier receipt incorrectly required or invented token usage")
	}
}

func TestReportedAnthropicCacheWriteTTLSplit(t *testing.T) {
	p := domain.ProtocolAnthropicMessages
	start := ObserveUsage(domain.UsageEvidence{}, []byte(`{"message":{"usage":{"input_tokens":100,"cache_read_input_tokens":20,"cache_creation_input_tokens":80,"cache_creation":{"ephemeral_5m_input_tokens":30,"ephemeral_1h_input_tokens":50}}}}`), "message_start", p)
	end := ObserveUsage(start, []byte(`{"usage":{"output_tokens":10}}`), "message_delta", p)
	u := end.Tokens()
	if u.PromptTokens != 200 || u.CacheWriteTokens != 80 || u.CacheWrite1hTokens != 50 || u.CompletionTokens != 10 {
		t.Fatalf("split usage %+v", u)
	}
	for _, body := range []string{
		`{"usage":{"input_tokens":100,"cache_creation_input_tokens":80}}`,
		`{"usage":{"input_tokens":100,"cache_creation_input_tokens":80,"cache_creation":{"ephemeral_1h_input_tokens":90}}}`,
		`{"usage":{"input_tokens":100,"cache_creation_input_tokens":80,"cache_creation":{"ephemeral_5m_input_tokens":20,"ephemeral_1h_input_tokens":50}}}`,
	} {
		u := ObserveUsage(domain.UsageEvidence{}, []byte(body), "json", p).Tokens()
		if u.CacheWriteTokens != 80 || u.CacheWrite1hTokens != 0 {
			t.Fatalf("unsupported/inconsistent split: %+v", u)
		}
	}
	// Kimi's Chat and Responses usage reports aggregate cache writes, not TTL;
	// do not infer a different price from the caller's requested TTL.
	openai := ObserveUsage(domain.UsageEvidence{}, []byte(`{"prompt_cache_options":{"ttl":"1h"},"usage":{"prompt_tokens":100,"prompt_tokens_details":{"cache_write_tokens":50}}}`), "json", domain.ProtocolOpenAIChat).Tokens()
	if openai.CacheWriteTokens != 50 || openai.CacheWrite1hTokens != 0 {
		t.Fatalf("invented TTL: %+v", openai)
	}
}
