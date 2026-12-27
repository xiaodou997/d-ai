package console

import (
	"fmt"
	"testing"

	"github.com/google/uuid"
	"xiaodou/dai/internal/ai/core/identity"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace"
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

func TestAssistantResumeFindsOnlyOwnedActiveWorkAndCurrentProjects(t *testing.T) {
	f := newAssistantFixture(t)
	ctx := t.Context()
	owner := workspace.Owner{Scope: identity.ScopeUser, TenantID: f.actor.TenantID, UserID: f.actor.UserID}
	s := workspaceapp.NewProjectService(workspacePG.NewProjectStore(f.pool), nil, workspaceapp.AssetLimits{})
	p, err := s.CreateProject(ctx, f.actor, ports.CreateProject{Title: "Project one"}, ports.Mutation{IdempotencyKey: "create"})
	if err != nil {
		t.Fatal(err)
	}
	ref := ports.ProjectReference{Kind: "thread", ResourceID: f.session.ID}
	link := func(key string, rev int64, remove bool) ports.ProjectSummary {
		t.Helper()
		result, err := s.LinkProject(ctx, f.actor, p.ID, ref, remove, ports.Mutation{IdempotencyKey: key, ExpectedRevision: rev})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	p = link("first", p.Revision, false)
	if retry := link("second", p.Revision, false); retry.Revision != p.Revision {
		t.Fatalf("duplicate link bumped revision: %+v", retry)
	}
	items, err := s.ProjectItems(ctx, f.actor, p.ID, ports.PageRequest{})
	if err != nil || len(items.Items) != 1 || !items.Items[0].AssistantBound {
		t.Fatalf("linked session: %+v %v", items, err)
	}
	id := f.submit(t, "resume", fmt.Sprintf(`{"content":"resume","project_id":%q}`, p.ID))
	if _, err := f.pool.Exec(ctx, `INSERT INTO ai_async_tasks(task_type,tenant_id,user_id,model_code,input_payload,owner_only,auth_user_id,auth_user_type,status,expires_at)
 SELECT 'console.assistant.chat',tenant_id,'assistant-peer',model_code,input_payload,true,'assistant-peer',4,'running',now()+interval '1 day'
 FROM ai_async_tasks WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	res, err := f.workspace.AssistantResume(ctx, owner, f.session.ID)
	if err != nil || res.ActiveTaskID != id || res.ActiveProjectID != p.ID || len(res.Projects) != 1 || res.Projects[0].ID != p.ID {
		t.Fatalf("resume=%+v %v", res, err)
	}
	foreign := owner
	foreign.UserID = "assistant-peer"
	if _, err = f.workspace.AssistantResume(ctx, foreign, f.session.ID); err == nil {
		t.Fatal("foreign owner read resume state")
	}
	f.start(t)
	if task := f.wait(t, id); task.Status != domain.TaskCompleted || f.replayer.count() != 1 {
		t.Fatal("unexpected model execution", task)
	}
	p = link("unlink", p.Revision, true)
	if noop := link("already-removed", p.Revision, true); noop.Revision != p.Revision {
		t.Fatal("redundant unlink bumped revision")
	}
	res, err = f.workspace.AssistantResume(ctx, owner, f.session.ID)
	if err != nil || res.ActiveTaskID != "" || len(res.Projects) != 0 {
		t.Fatalf("stale context: %+v %v", res, err)
	}
	p, err = s.SetProjectState(ctx, f.actor, p.ID, "archived", ports.Mutation{IdempotencyKey: "archive", ExpectedRevision: p.Revision})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.LinkProject(ctx, f.actor, p.ID, ref, false, ports.Mutation{IdempotencyKey: "stale", ExpectedRevision: p.Revision}); err == nil {
		t.Fatal("archived project relinked")
	}
}
