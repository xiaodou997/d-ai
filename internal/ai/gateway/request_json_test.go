package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"xiaodou/dai/internal/ai/core/identity"
	"xiaodou/dai/internal/ai/domain"
)

func TestRuntimeJSONObjectContract(t *testing.T) {
	for _, tc := range []struct {
		body  string
		valid bool
	}{
		{`{"a":[{"name":"one"},{"name":"two"}],"value":"你好"}`, true},
		{`{"a":1,"a":2}`, false},
		{`{"a":[{"name":1,"n\u0061me":2}]}`, false},
		{`{"Model":"example"}`, false},
		{`{"schema":{"A":1,"a":2}}`, true},
		{`{} {}`, false}, {`[]`, false},
	} {
		if got := validRequestObject([]byte(tc.body)); got != tc.valid {
			t.Errorf("valid(%s)=%v", tc.body, got)
		}
	}
}

func TestAmbiguousJSONRejectedBeforeExecution(t *testing.T) {
	gw := &Gateway{}
	for _, path := range []string{"/v1/responses", "/v1/chat/completions", "/v1/messages", "/v1/images/generations"} {
		req := httptest.NewRequest("POST", path, strings.NewReader(`{"model":"example","input":[{"label":"a","label":"b"}]}`))
		req.Header.Set("Content-Type", "application/json")
		req = req.WithContext(context.WithValue(req.Context(), runtimeAuthContextKey{}, RuntimeAuth{Subject: identity.Subject{TenantID: "tenant"}}))
		w := httptest.NewRecorder()
		capability := domain.CapabilityChat
		if path == "/v1/images/generations" {
			capability = domain.CapabilityImage
		}
		gw.handleRuntime(capability).ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), invalidRequestObject) {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	req := httptest.NewRequest("POST", "/v1/tasks", strings.NewReader(`{"type":"chat","input":{"label":1,"label":2}}`))
	req.Header.Set("Content-Type", "application/json")
	if _, err := decodeTaskSubmission(httptest.NewRecorder(), req); err == nil {
		t.Fatal("ambiguous task was admitted")
	}
}
