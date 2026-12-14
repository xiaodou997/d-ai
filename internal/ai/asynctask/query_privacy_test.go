package asynctask

import (
	"encoding/json"
	"testing"
	"xiaodou/dai/internal/ai/core/identity"
)

func TestTaskOperationalViewDoesNotExposeAnotherOwnersContent(t *testing.T) {
	row := taskRow{TenantID: "t", UserID: "u", Input: json.RawMessage(`{"text":"private"}`), Output: json.RawMessage(`{"url":"private"}`), Metadata: json.RawMessage(`{"secret":"private"}`), WebhookURL: "https://private", IdempotencyKey: "private", ErrorMessage: "private provider echo", RequestID: "r"}
	tenant := identity.Subject{Scope: identity.ScopeTenant, TenantID: "t"}
	if !visible(tenant, row) || ownsTask(tenant, row) {
		t.Fatal("legacy tenant metadata ownership incorrect")
	}
	view := viewForViewer(tenant, row)
	if len(view.Input)+len(view.Output)+len(view.Metadata) > 0 || view.WebhookURL != "" || view.IdempotencyKey != "" || view.ErrorMessage != "" || view.RequestID != "r" {
		t.Fatal("private content in operational view", view)
	}
	owner := identity.Subject{Scope: identity.ScopeUser, TenantID: "t", UserID: "u"}
	if !ownsTask(owner, row) || len(viewForViewer(owner, row).Input) == 0 {
		t.Fatal("owner lost content")
	}
	row.OwnerOnly = true
	if visible(tenant, row) {
		t.Fatal("private web task exposed")
	}
}
