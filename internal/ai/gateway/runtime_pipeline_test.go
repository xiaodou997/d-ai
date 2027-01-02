package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"xiaodou/dai/internal/ai/core/catalog"
	coreidentity "xiaodou/dai/internal/ai/core/identity"
	coreruntime "xiaodou/dai/internal/ai/core/runtime"
	"xiaodou/dai/internal/ai/core/surface"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/serving"
)

type runExecutorStub struct {
	input  coreruntime.ExecutionInput
	result coreruntime.Result
	err    error
}

func (s *runExecutorStub) Execute(_ context.Context, in coreruntime.ExecutionInput) (coreruntime.Result, error) {
	s.input = in
	if s.err != nil {
		return s.result, s.err
	}
	if in.Envelope.ResponseWriter != nil {
		in.Envelope.ResponseWriter.WriteHeader(http.StatusCreated)
	}
	return coreruntime.Result{StatusCode: http.StatusCreated, CreatedAt: time.Now()}, nil
}

func TestHandleRuntimeUsesRuntimeEngine(t *testing.T) {
	executor := &runExecutorStub{}
	gw := &Gateway{
		runtimeEngine: executor,
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(`{"model":"claude-opus-4-1","stream":true,"messages":[{"role":"user","content":"hello"}]}`))
	req = req.WithContext(context.WithValue(req.Context(), runtimeAuthContextKey{}, RuntimeAuth{
		Subject: coreidentity.Subject{
			AuthMethod:    coreidentity.AuthMethodAPIKey,
			RequestSource: coreidentity.RequestSourceAPIKey,
			Scope:         coreidentity.ScopeTenant,
			TenantID:      "tenant-a",
			APIKeyID:      "key-1",
			AllowedModels: []string{"gpt-5.4"},
			GroupID:       "group-1",
		},
	}))
	rec := httptest.NewRecorder()

	gw.handleRuntime(domain.CapabilityChat).ServeHTTP(rec, req)

	if executor.input.Subject.AuthMethod != coreidentity.AuthMethodAPIKey {
		t.Fatalf("subject auth method = %q, want api_key", executor.input.Subject.AuthMethod)
	}
	if executor.input.Request.ClientSurface != surface.AnthropicMessages {
		t.Fatalf("client surface = %q, want anthropic_messages", executor.input.Request.ClientSurface)
	}
	if executor.input.Request.RequestedModel != "claude-opus-4-1" {
		t.Fatalf("requested model = %q", executor.input.Request.RequestedModel)
	}
	if !executor.input.Request.Stream {
		t.Fatal("expected stream=true")
	}
	if executor.input.Request.ClientSurface != surface.AnthropicMessages {
		t.Fatalf("executor client surface = %q, want anthropic_messages", executor.input.Request.ClientSurface)
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201", rec.Code)
	}
}

func TestHandleRuntimeInvalidJSONReturnsInvalidBody(t *testing.T) {
	executor := &runExecutorStub{}
	gw := &Gateway{
		runtimeEngine: executor,
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{`))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(context.WithValue(req.Context(), runtimeAuthContextKey{}, RuntimeAuth{
		Subject: coreidentity.Subject{
			AuthMethod:    coreidentity.AuthMethodAPIKey,
			RequestSource: coreidentity.RequestSourceAPIKey,
			Scope:         coreidentity.ScopeTenant,
			TenantID:      "tenant-a",
			APIKeyID:      "key-1",
		},
	}))
	rec := httptest.NewRecorder()

	gw.handleRuntime(domain.CapabilityChat).ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "invalid_body") {
		t.Fatalf("body = %s, want invalid_body", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "invalid_service_tier") {
		t.Fatalf("body = %s, should not contain invalid_service_tier", rec.Body.String())
	}
}

func TestHandleRuntimeReturnsForbiddenWhenClientSurfaceIsNotAllowed(t *testing.T) {
	executor := &runExecutorStub{err: &serving.APIError{
		Status: http.StatusForbidden, Code: "endpoint_not_allowed", Message: "endpoint not allowed",
	}}
	gw := &Gateway{
		runtimeEngine: executor,
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"gpt-5","messages":[{"role":"user","content":"hello"}]}`))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(context.WithValue(req.Context(), runtimeAuthContextKey{}, RuntimeAuth{
		Subject: coreidentity.Subject{
			AuthMethod:    coreidentity.AuthMethodAPIKey,
			RequestSource: coreidentity.RequestSourceAPIKey,
			Scope:         coreidentity.ScopeTenant,
			TenantID:      "tenant-a",
			APIKeyID:      "key-1",
		},
	}))
	rec := httptest.NewRecorder()

	gw.handleRuntime(domain.CapabilityChat).ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "endpoint_not_allowed") {
		t.Fatalf("body = %s, want endpoint_not_allowed", rec.Body.String())
	}
}

func TestHandleEmbeddingsUsesRuntimeEngine(t *testing.T) {
	executor := &runExecutorStub{}
	gw := &Gateway{
		runtimeEngine: executor,
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/embeddings", strings.NewReader(`{"model":"text-embedding-3-large","input":"hello"}`))
	req = req.WithContext(context.WithValue(req.Context(), runtimeAuthContextKey{}, RuntimeAuth{
		Subject: coreidentity.Subject{
			AuthMethod:    coreidentity.AuthMethodAPIKey,
			RequestSource: coreidentity.RequestSourceAPIKey,
			Scope:         coreidentity.ScopeTenant,
			TenantID:      "tenant-a",
			APIKeyID:      "key-1",
		},
	}))
	rec := httptest.NewRecorder()

	gw.handleRuntime(domain.CapabilityEmbedding).ServeHTTP(rec, req)

	if executor.input.Request.ClientSurface != surface.OpenAIEmbeddings {
		t.Fatalf("client surface = %q, want openai_embeddings", executor.input.Request.ClientSurface)
	}
	if executor.input.Request.Capability != "embedding" {
		t.Fatalf("capability = %q, want embedding", executor.input.Request.Capability)
	}
}

func TestHandleGeminiRuntimeUsesRuntimeEngine(t *testing.T) {
	executor := &runExecutorStub{}
	gw := &Gateway{
		runtimeEngine: executor,
	}

	req := httptest.NewRequest(http.MethodPost, "/v1beta/models/text-embedding-004:embedContent", strings.NewReader(`{"content":{"parts":[{"text":"hello"}]}}`))
	routeCtx := chi.NewRouteContext()
	routeCtx.URLParams.Add("modelAction", "text-embedding-004:embedContent")
	req = req.WithContext(context.WithValue(req.Context(), runtimeAuthContextKey{}, RuntimeAuth{
		Subject: coreidentity.Subject{
			AuthMethod:    coreidentity.AuthMethodAPIKey,
			RequestSource: coreidentity.RequestSourceAPIKey,
			Scope:         coreidentity.ScopeTenant,
			TenantID:      "tenant-a",
			APIKeyID:      "key-1",
		},
	}))
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, routeCtx))
	rec := httptest.NewRecorder()

	gw.handleGeminiRuntime(rec, req)

	if executor.input.Request.ClientSurface != surface.GeminiEmbeddings {
		t.Fatalf("client surface = %q, want gemini_embeddings", executor.input.Request.ClientSurface)
	}
	if executor.input.Request.RequestedModel != "text-embedding-004" {
		t.Fatalf("requested model = %q", executor.input.Request.RequestedModel)
	}
	if executor.input.Request.Capability != "embedding" {
		t.Fatalf("capability = %q, want embedding", executor.input.Request.Capability)
	}
}

func TestHandleGeminiImageRuntimeUsesRuntimeEngine(t *testing.T) {
	executor := &runExecutorStub{}
	gw := &Gateway{
		runtimeEngine: executor,
	}

	req := httptest.NewRequest(http.MethodPost, "/v1beta/models/gemini-3.1-flash-image:generateContent", strings.NewReader(`{"generationConfig":{"responseModalities":["TEXT","IMAGE"]},"contents":[{"role":"user","parts":[{"text":"draw a poster"}]}]}`))
	routeCtx := chi.NewRouteContext()
	routeCtx.URLParams.Add("modelAction", "gemini-3.1-flash-image:generateContent")
	req = req.WithContext(context.WithValue(req.Context(), runtimeAuthContextKey{}, RuntimeAuth{
		Subject: coreidentity.Subject{
			AuthMethod:    coreidentity.AuthMethodAPIKey,
			RequestSource: coreidentity.RequestSourceAPIKey,
			Scope:         coreidentity.ScopeTenant,
			TenantID:      "tenant-a",
			APIKeyID:      "key-1",
		},
	}))
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, routeCtx))
	rec := httptest.NewRecorder()

	gw.handleGeminiRuntime(rec, req)

	if executor.input.Request.ClientSurface != surface.GeminiImages {
		t.Fatalf("client surface = %q, want gemini_images", executor.input.Request.ClientSurface)
	}
	if executor.input.Request.Capability != catalog.CapabilityImageGeneration {
		t.Fatalf("capability = %q, want image_generation", executor.input.Request.Capability)
	}
	if executor.input.Request.ClientSurface != surface.GeminiImages {
		t.Fatalf("executor client surface = %q, want gemini_images", executor.input.Request.ClientSurface)
	}
	if executor.input.Request.Capability != catalog.CapabilityImageGeneration {
		t.Fatalf("executor capability = %q, want image_generation", executor.input.Request.Capability)
	}
}

func TestHandleRuntimePreservesImageCountBeforeExecution(t *testing.T) {
	executor := &runExecutorStub{}
	gw := &Gateway{
		runtimeEngine: executor,
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/images/generations", strings.NewReader(`{"model":"gpt-image-1","prompt":"poster","n":1,"size":"1024x1024"}`))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(context.WithValue(req.Context(), runtimeAuthContextKey{}, RuntimeAuth{
		Subject: coreidentity.Subject{
			AuthMethod:    coreidentity.AuthMethodAPIKey,
			RequestSource: coreidentity.RequestSourceAPIKey,
			Scope:         coreidentity.ScopeTenant,
			TenantID:      "tenant-a",
			APIKeyID:      "key-1",
		},
	}))
	rec := httptest.NewRecorder()

	gw.handleRuntime(domain.CapabilityImage).ServeHTTP(rec, req)

	var payload map[string]any
	if err := json.Unmarshal(executor.input.Envelope.ClientBody, &payload); err != nil {
		t.Fatalf("unmarshal executor body: %v", err)
	}
	if payload["n"] != float64(1) {
		t.Fatalf("executor body n = %#v, want 1", payload["n"])
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201", rec.Code)
	}
}

func TestHandleRuntimeRejectsImageEditWithoutImageURLBeforeResolution(t *testing.T) {
	executor := &runExecutorStub{}
	gw := &Gateway{
		runtimeEngine: executor,
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/images/edits", strings.NewReader(`{
		"model":"gpt-image-1",
		"prompt":"edit this image",
		"images":[{}]
	}`))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(context.WithValue(req.Context(), runtimeAuthContextKey{}, RuntimeAuth{
		Subject: coreidentity.Subject{
			AuthMethod:    coreidentity.AuthMethodAPIKey,
			RequestSource: coreidentity.RequestSourceAPIKey,
			Scope:         coreidentity.ScopeTenant,
			TenantID:      "tenant-a",
			APIKeyID:      "key-1",
		},
	}))
	rec := httptest.NewRecorder()

	gw.handleRuntime(domain.CapabilityImage).ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "images[0].image_url") {
		t.Fatalf("body = %s, want current image_url validation error", rec.Body.String())
	}
	if executor.input.Request.RequestID != "" {
		t.Fatal("resolver should not run for an invalid image edit request")
	}
	if executor.input.Request.RequestID != "" {
		t.Fatal("executor should not run for an invalid image edit request")
	}
}

func TestHandleRuntimeFiltersExternalImageQualityAndStyle(t *testing.T) {
	tests := []struct {
		name string
		path string
		body string
	}{
		{
			name: "generation",
			path: "/v1/images/generations",
			body: `{"model":"gpt-image-1","prompt":"poster","quality":"high","style":"vivid"}`,
		},
		{
			name: "edit",
			path: "/v1/images/edits",
			body: `{"model":"gpt-image-1","prompt":"edit","images":[{"image_url":"https://example.com/ref.png"}],"quality":"high","style":"vivid"}`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			executor := &runExecutorStub{}
			gw := &Gateway{runtimeEngine: executor}
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			req = req.WithContext(context.WithValue(req.Context(), runtimeAuthContextKey{}, RuntimeAuth{
				Subject: coreidentity.Subject{
					AuthMethod: coreidentity.AuthMethodAPIKey, RequestSource: coreidentity.RequestSourceAPIKey,
					Scope: coreidentity.ScopeTenant, TenantID: "tenant-a", APIKeyID: "key-1",
				},
			}))
			rec := httptest.NewRecorder()

			gw.handleRuntime(domain.CapabilityImage).ServeHTTP(rec, req)

			if rec.Code != http.StatusCreated {
				t.Fatalf("status = %d, want 201; body=%s", rec.Code, rec.Body.String())
			}
			var payload map[string]any
			if err := json.Unmarshal(executor.input.Envelope.ClientBody, &payload); err != nil {
				t.Fatalf("unmarshal executor body: %v", err)
			}
			for _, field := range []string{"quality", "style"} {
				if _, ok := payload[field]; ok {
					t.Fatalf("executor body must not include %s: %#v", field, payload)
				}
			}
		})
	}
}

func TestReplayPreservesBillingOriginThroughRuntime(t *testing.T) {
	executor := &runExecutorStub{}
	gw := &Gateway{runtimeEngine: executor}
	old := time.Now().AddDate(-2, 0, 0)
	result := gw.Replay(context.Background(), ReplayInput{
		Subject:    coreidentity.Subject{AuthMethod: coreidentity.AuthMethodAPIKey, Scope: coreidentity.ScopeTenant, TenantID: "tenant-a"},
		Capability: domain.CapabilityChat, Protocol: domain.ProtocolOpenAIChat,
		ClientPath: "/v1/chat/completions", Body: []byte(`{"model":"test","messages":[{"role":"user","content":"hi"}]}`),
		RequestID: "retired-task", BillingOriginAt: old,
	})
	if result.StatusCode != http.StatusCreated {
		t.Fatalf("replay did not reach runtime: %d %s", result.StatusCode, result.Body)
	}
	if executor.input.Request.RequestID != "retired-task" || !executor.input.Request.BillingOriginAt.Equal(old) {
		t.Fatalf("replay lost immutable identity: %+v", executor.input.Request)
	}
	req, err := buildRuntimeServingRequest(executor.input)
	if err != nil {
		t.Fatal(err)
	}
	if !req.BillingOriginAt.Equal(old) || req.StartedAt.Before(time.Now().Add(-time.Minute)) {
		t.Fatalf("billing origin or fresh ingress time lost: origin=%v started=%v", req.BillingOriginAt, req.StartedAt)
	}
}

func TestReplayPropagatesAssistantAttemptGuard(t *testing.T) {
	executor := &runExecutorStub{}
	gw := &Gateway{runtimeEngine: executor}
	checked := false
	gw.Replay(t.Context(), ReplayInput{
		Subject:    coreidentity.Subject{AuthMethod: coreidentity.AuthMethodJWT, Scope: coreidentity.ScopeUser, TenantID: "t", UserID: "u"},
		Capability: domain.CapabilityChat, Protocol: domain.ProtocolOpenAIChat, ClientPath: "/v1/chat/completions",
		Body:          []byte(`{"model":"m","messages":[{"role":"user","content":"hello"}]}`),
		BeforeAttempt: func(context.Context) error { checked = true; return nil },
	})
	req, err := buildRuntimeServingRequest(executor.input)
	if err != nil || req.BeforeAttempt == nil {
		t.Fatal("guard lost between replay and serving", err)
	}
	if err := req.BeforeAttempt(t.Context()); err != nil || !checked {
		t.Fatal("guard not preserved", err)
	}
}

func TestReplayStreamObserverRetainsExactBufferedResponse(t *testing.T) {
	w := newBufferedResponseWriter()
	var observed strings.Builder
	w.onChunk = func(p []byte) { observed.Write(p) }
	for _, part := range []string{"data: {\"text\":", "\"hello\"}\n\n", "data: [DONE]\n\n"} {
		if _, err := w.Write([]byte(part)); err != nil {
			t.Fatal(err)
		}
		w.Flush()
	}
	if observed.String() != w.buf.String() || !strings.Contains(observed.String(), "hello") {
		t.Fatal("observer changed response", observed.String(), w.buf.String())
	}
}

func TestCompactAdmissionAndRequestProjection(t *testing.T) {
	for _, stream := range []bool{false, true} {
		executor := &runExecutorStub{}
		gw := &Gateway{runtimeEngine: executor}
		requestBody := `{"model":"example","input":[],"stream":false}`
		if stream {
			requestBody = `{"model":"example","input":[],"stream":true}`
		}
		r := httptest.NewRequest(http.MethodPost, domain.ResponsesCompactPath, strings.NewReader(requestBody))
		r = r.WithContext(context.WithValue(r.Context(), runtimeAuthContextKey{}, RuntimeAuth{Subject: coreidentity.Subject{TenantID: "tenant", GroupID: "group", APIKeyID: "key"}}))
		rec := httptest.NewRecorder()
		gw.handleRuntime(domain.CapabilityChat).ServeHTTP(rec, r)
		if stream {
			if rec.Code != 400 || executor.input.Request.RequestedModel != "" {
				t.Fatalf("unexpected stream acceptance: %d", rec.Code)
			}
		} else if executor.input.Request.ClientSurface != surface.OpenAIResponses || executor.input.Request.Stream || strings.Contains(string(executor.input.Envelope.ClientBody), `"stream"`) {
			t.Fatalf("bad native compact request: %+v", executor.input.Request)
		}
	}
}

func TestForceStreamKeepsExactToolArguments(t *testing.T) {
	executor := &runExecutorStub{}
	gw := &Gateway{runtimeEngine: executor}
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"model","stream":false,"messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"lookup","parameters":{"maximum":9007199254740993}}}]}`))
	subject := &coreidentity.Subject{TenantID: "tenant-a", Scope: coreidentity.ScopeTenant, AuthMethod: coreidentity.AuthMethodAPIKey}
	gw.ExecuteRuntime(httptest.NewRecorder(), req, domain.CapabilityChat, RuntimeOverride{}, subject, true)
	if !executor.input.Request.Stream || !strings.Contains(string(executor.input.Request.Body), "9007199254740993") {
		t.Fatalf("forced stream body=%s", executor.input.Request.Body)
	}
}

func TestMessagesCapacityExhaustionIsNotARequestError(t *testing.T) {
	for _, code := range []string{"upstream_capacity_exhausted", "rate_limit_exceeded"} {
		for _, stream := range []string{"true", "false"} {
			g := &Gateway{runtimeEngine: &runExecutorStub{err: &serving.APIError{Status: http.StatusTooManyRequests, Code: code, Message: "try later"}}}
			r := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(`{"model":"public","stream":`+stream+`,"messages":[{"role":"user","content":"sample"}]}`))
			r = r.WithContext(context.WithValue(r.Context(), runtimeAuthContextKey{}, RuntimeAuth{Subject: coreidentity.Subject{
				AuthMethod: coreidentity.AuthMethodAPIKey, RequestSource: coreidentity.RequestSourceAPIKey, Scope: coreidentity.ScopeTenant, TenantID: "tenant-a", APIKeyID: "key-1", GroupID: "group-1",
			}}))
			w := httptest.NewRecorder()
			g.handleRuntime(domain.CapabilityChat).ServeHTTP(w, r)
			var got struct {
				Type  string
				Error struct{ Type, Message, Code string }
			}
			if json.Unmarshal(w.Body.Bytes(), &got) != nil || w.Code != http.StatusTooManyRequests || got.Type != "error" || got.Error.Type != "rate_limit_error" || got.Error.Message != "try later" || got.Error.Code != "" {
				t.Fatalf("%s stream=%s status=%d body=%s", code, stream, w.Code, w.Body)
			}
		}
	}
}
