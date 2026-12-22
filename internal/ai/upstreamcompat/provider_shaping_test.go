package upstreamcompat

import (
	"testing"

	"xiaodou/dai/internal/ai/domain"
)

func TestBuildHeadersForwardsOutboundUserAgent(t *testing.T) {
	cand := &domain.RouteCandidate{
		Protocol:         domain.ProtocolOpenAIChat,
		APIKeyCiphertext: "sk-abc",
	}

	headers := BuildHeaders(cand, RequestMeta{OutboundUserAgent: "curl/8.7.1"})
	if got := headers["user-agent"]; got != "curl/8.7.1" {
		t.Fatalf("user-agent = %q, want curl/8.7.1", got)
	}
}

func TestBuildURLRejectsFixedProviderWithoutClientRuntime(t *testing.T) {
	cand := &domain.RouteCandidate{
		Protocol:          domain.ProtocolAnthropicMessages,
		FixedProviderType: domain.FixedProviderClaudeOAuth,
	}
	if _, err := BuildURL(cand, RequestMeta{}); err == nil {
		t.Fatal("BuildURL() error = nil")
	}
}

func TestBuildURLUsesEndpointPathOverrideAndModelTemplate(t *testing.T) {
	cand := &domain.RouteCandidate{
		Protocol: domain.ProtocolGeminiGenerate, BaseURL: "https://gateway.example/google",
		RequestPath: "/google/v2/models/{model}:generate", UpstreamModel: "gemini-test",
	}
	got, err := BuildURL(cand, RequestMeta{})
	if err != nil {
		t.Fatalf("BuildURL() error = %v", err)
	}
	if got != "https://gateway.example/google/v2/models/gemini-test:generate" {
		t.Fatalf("BuildURL() = %q", got)
	}
}

func TestBuildHeadersUsesEndpointAuthScheme(t *testing.T) {
	cand := &domain.RouteCandidate{
		Protocol: domain.ProtocolOpenAIResponses, APIKeyCiphertext: "secret",
		EndpointAuthScheme: domain.EndpointAuthCustomHeader, EndpointAuthHeader: "X-Provider-Key",
	}
	headers := BuildHeaders(cand, RequestMeta{})
	if headers["X-Provider-Key"] != "secret" || headers["Authorization"] != "" {
		t.Fatalf("headers = %#v", headers)
	}
}

func TestCompactionUsesNativePaths(t *testing.T) {
	for _, tc := range []struct{ base, path, want string }{
		{"https://example.test", "", "https://example.test/v1/responses/compact"},
		{"https://example.test/v1", "", "https://example.test/v1/responses/compact"},
		{"https://example.test", "/custom/responses?api-version=1", "https://example.test/custom/responses/compact?api-version=1"},
		{"https://example.test", "/custom/responses/compact", "https://example.test/custom/responses/compact"},
	} {
		got, err := BuildURL(&domain.RouteCandidate{Protocol: domain.ProtocolOpenAIResponses, BaseURL: tc.base, RequestPath: tc.path}, RequestMeta{ClientPath: domain.ResponsesCompactPath})
		if got != tc.want || err != nil {
			t.Errorf("%q %q => %s, %v", tc.base, tc.path, got, err)
		}
	}
	if _, err := BuildURL(&domain.RouteCandidate{Protocol: domain.ProtocolOpenAIChat}, RequestMeta{ClientPath: domain.ResponsesCompactPath}); err == nil {
		t.Fatal("compact accidentally sent to chat/completions")
	}
}

func TestClaude56StaticRouteOmitNullSampling(t *testing.T) {
	body := []byte(`{"model":"alias","temperature":null,"top_p":0}`)
	got, err := ApplyRequestBodyTransform(&domain.RouteCandidate{Protocol: domain.ProtocolAnthropicMessages, UpstreamModel: "claude-opus-5-6"}, RequestMeta{}, body)
	if err != nil || string(got) != `{"model":"alias","top_p":0}` {
		t.Fatalf("static route: %s, %v", got, err)
	}
	for _, candidate := range []*domain.RouteCandidate{
		{Protocol: domain.ProtocolAnthropicMessages, UpstreamModel: "claude-opus-4-6"},
		{Protocol: domain.ProtocolOpenAIChat, UpstreamModel: "claude-opus-5-6"},
		{Protocol: domain.ProtocolAnthropicMessages, UpstreamModel: "claude-opus-5-6", FixedProviderType: domain.FixedProviderClaudeOAuth},
	} {
		got, err := ApplyRequestBodyTransform(candidate, RequestMeta{}, body)
		if err != nil || string(got) != string(body) {
			t.Fatalf("unrelated route changed: %s %v", got, err)
		}
	}
}
