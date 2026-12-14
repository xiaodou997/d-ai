package console

import (
	"fmt"
	"testing"

	"github.com/google/uuid"
	"xiaodou/dai/internal/ai/domain"
	workspacePG "xiaodou/dai/internal/ai/workspace/adapters/postgres"
	workspaceapp "xiaodou/dai/internal/ai/workspace/application"
	workspacedomain "xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

func TestAssistantProjectOriginAndExecutionGuard(t *testing.T) {
	for _, change := range []string{"success", "foreign", "unlinked", "deleted-before-attempt"} {
		t.Run(change, func(t *testing.T) {
			f := newAssistantFixture(t)
			ctx := t.Context()
			s := workspaceapp.NewProjectService(workspacePG.NewProjectStore(f.pool), nil, workspaceapp.AssetLimits{})
			owner := f.actor
			if change == "foreign" {
				owner.UserID = "assistant-peer"
			}
			p, e := s.CreateProject(ctx, owner, ports.CreateProject{Title: "Private project"}, ports.Mutation{IdempotencyKey: "create-project"})
			if e != nil {
				t.Fatal(e)
			}
			if change != "foreign" && change != "unlinked" {
				p, e = s.LinkProject(ctx, f.actor, p.ID, ports.ProjectReference{Kind: "thread", ResourceID: f.session.ID}, false, ports.Mutation{IdempotencyKey: "link", ExpectedRevision: p.Revision})
				if e != nil {
					t.Fatal(e)
				}
			}
			if change == "deleted-before-attempt" {
				f.replayer.beforeCheck = func() {
					if _, e := s.SetProjectState(ctx, f.actor, p.ID, "deleted", ports.Mutation{IdempotencyKey: "delete", ExpectedRevision: p.Revision}); e != nil {
						t.Error(e)
					}
				}
			}
			f.start(t)
			id := f.submit(t, "project-turn", fmt.Sprintf(`{"content":"hello","project_id":%q}`, p.ID))
			task := f.wait(t, id)
			if change != "success" {
				if task.Status != domain.TaskFailed || f.replayer.count() != 0 || task.CallerCharge != 0 {
					t.Fatal("unauthorized project reached paid model", task, f.replayer.count())
				}
				return
			}
			if task.Status != domain.TaskCompleted || f.replayer.count() != 1 {
				t.Fatal(task)
			}
			run, e := f.runtime.Run(ctx, f.actor, f.session.ID, id)
			if e != nil || run.ProjectID != p.ID {
				t.Fatal(run, e)
			}
			origin, e := s.RequestOrigin(ctx, f.actor, run.RequestID)
			if e != nil || origin.ProjectID != p.ID || origin.RunID != run.ID || origin.SessionID != f.session.ID || origin.ProjectTitle != p.Title {
				t.Fatal(origin, e)
			}
			for _, a := range []workspacedomain.Actor{{UserID: "assistant-peer", TenantID: f.actor.TenantID, Role: workspacedomain.RoleCustomer}, {UserID: "assistant-tenant-admin", TenantID: f.actor.TenantID, Role: workspacedomain.RoleTenant}, {UserID: "admin", Role: workspacedomain.RolePlatformAdmin}} {
				if _, e = s.RequestOrigin(ctx, a, run.RequestID); e == nil {
					t.Fatal("private origin leaked", a)
				}
			}
			if _, e = f.pool.Exec(ctx, `UPDATE ai_workspace_assistant_runs SET project_id=$1 WHERE id=$2`, uuid.NewString(), run.ID); e == nil {
				t.Fatal("project provenance mutable")
			}
		})
	}
}
