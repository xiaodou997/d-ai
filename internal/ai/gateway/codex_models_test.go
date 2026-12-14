package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"xiaodou/dai/internal/ai/core/identity"
	"xiaodou/dai/internal/ai/domain"
)

type catalogFixture func(context.Context, identity.Subject) ([]domain.CodexCatalogEntry, error)

func (f catalogFixture) ListCodexModels(ctx context.Context, s identity.Subject) ([]domain.CodexCatalogEntry, error) {
	return f(ctx, s)
}

func TestCodexModelsWireContract(t *testing.T) {
	gw := &Gateway{codexCatalog: catalogFixture(func(_ context.Context, s identity.Subject) ([]domain.CodexCatalogEntry, error) {
		if s.GroupID != "group" {
			t.Fatalf("wrong subject %+v", s)
		}
		return []domain.CodexCatalogEntry{
			{Slug: "dai-test-alias", Limits: domain.CodexModelLimits{
				ImageInput: true, ContextWindow: 30000, DefaultEffort: "high",
				ReasoningLevels: []domain.CodexReasoningLevel{
					{Effort: "high", Description: "High"},
					{Effort: "future-level", Description: "Model-defined effort"},
				},
			}},
			{Slug: "dai-text-only"},
		}, nil
	})}
	r := httptest.NewRequest("GET", "/v1/codex/models?client_version=0.172.0", nil)
	w := httptest.NewRecorder()
	gw.handleCodexModels(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status %d", w.Code)
	}
	r = r.WithContext(context.WithValue(r.Context(), runtimeAuthContextKey{}, RuntimeAuth{Subject: identity.Subject{GroupID: "group"}}))
	w = httptest.NewRecorder()
	gw.handleCodexModels(w, r)
	if w.Code != 200 || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal(w.Result().Status)
	}
	check := func(raw []byte) {
		t.Helper()
		var body struct {
			Models []struct {
				Efforts []domain.CodexReasoningLevel `json:"supported_reasoning_levels"`
				Default string                       `json:"default_reasoning_level"`
				Slug    string
				Window  *int     `json:"context_window"`
				Modes   []string `json:"input_modalities"`
			}
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatal(err)
		}
		if len(body.Models) != 2 || body.Models[0].Slug != "dai-test-alias" || body.Models[0].Window == nil || *body.Models[0].Window != 30000 || len(body.Models[0].Modes) != 2 || body.Models[0].Modes[1] != "image" || body.Models[1].Window != nil || len(body.Models[1].Modes) != 1 || body.Models[1].Modes[0] != "text" {
			t.Fatalf("unexpected models: %+v", body.Models)
		}
		if len(body.Models[0].Efforts) != 2 || body.Models[0].Efforts[0].Effort != "high" || body.Models[0].Efforts[1].Effort != "future-level" || body.Models[0].Default != "high" || len(body.Models[1].Efforts) != 0 || body.Models[1].Default != "" {
			t.Fatalf("unexpected reasoning options: %+v", body.Models)
		}
	}
	check(w.Body.Bytes())
	if bin := os.Getenv("DAI_TEST_CODEX_BIN"); bin != "" {
		catalog := filepath.Join(t.TempDir(), "catalog.json")
		if err := os.WriteFile(catalog, w.Body.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, "debug", "models", "-c", "model_catalog_json="+strconv.Quote(catalog), "-c", `model_provider="dai_catalog_test"`, "-c", `model_providers.dai_catalog_test={name="D-AI test",base_url="http://127.0.0.1:1",wire_api="responses"}`)
		raw, err := cmd.Output()
		if err != nil {
			if e, ok := err.(*exec.ExitError); ok {
				t.Fatalf("CLI catalog: %s", e.Stderr)
			}
			t.Fatal(err)
		}
		check(raw)
	}
}
