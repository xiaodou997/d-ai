package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWorkspaceMutationHeadersPassConfiguredCORS(t *testing.T) {
	router, _ := New(Options{Title: "test", Version: "test", CORSOrigins: []string{"https://portal.example.test"}})
	request := httptest.NewRequest(http.MethodOptions, "/api/v1/users/me/workspace/assistants", nil)
	request.Header.Set("Origin", "https://portal.example.test")
	request.Header.Set("Access-Control-Request-Method", http.MethodPatch)
	request.Header.Set("Access-Control-Request-Headers", "authorization,content-type,idempotency-key,x-expected-revision")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	allowed := strings.ToLower(response.Header().Get("Access-Control-Allow-Headers"))
	if response.Code != http.StatusOK || !strings.Contains(allowed, "idempotency-key") || !strings.Contains(allowed, "x-expected-revision") {
		t.Fatalf("workspace preflight rejected: %d %v", response.Code, response.Header())
	}
}
