package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	aierrors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace/adapters/postgres"
	"xiaodou/dai/internal/ai/workspace/application"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
	"xiaodou/dai/internal/dbtest"
)

var user = domain.Actor{UserID: "u1", TenantID: "t1", Role: domain.RoleCustomer}
var peer = domain.Actor{UserID: "u2", TenantID: "t1", Role: domain.RoleCustomer}
var other = domain.Actor{UserID: "u3", TenantID: "t2", Role: domain.RoleCustomer}
var tenant = domain.Actor{UserID: "tenant1", TenantID: "t1", Role: domain.RoleTenant}
var tenant2 = domain.Actor{UserID: "tenant2", TenantID: "t2", Role: domain.RoleTenant}
var admin = domain.Actor{UserID: "admin", Role: domain.RolePlatformAdmin}
var super = domain.Actor{UserID: "super", Role: domain.RoleSuperAdmin}

func setup(t *testing.T) (*pgxpool.Pool, *application.AssistantService) {
	t.Helper()
	pool, cleanup, err := dbtest.OpenIsolatedSchemaPool(t.Context(), dbtest.PoolOptions{MaxConns: 8})
	if err != nil {
		t.Fatal("real PostgreSQL is required:", err)
	}
	t.Cleanup(func() {
		if err := cleanup(context.Background()); err != nil {
			t.Error(err)
		}
	})
	_, err = pool.Exec(t.Context(), `INSERT INTO iam_tenants(tenant_id,tenant_name) VALUES('t1','Tenant One'),('t2','Tenant Two');
 INSERT INTO iam_accounts(user_id,tenant_id,username,password_hash,user_type) VALUES
 ('u1','t1','u1','test',4),('u2','t1','u2','test',4),('u3','t2','u3','test',4),('tenant1','t1','tenant1','test',3),('tenant2','t2','tenant2','test',3),('admin',NULL,'admin','test',2),('super',NULL,'super','test',1);`)
	if err != nil {
		t.Fatal(err)
	}
	return pool, application.NewAssistantService(postgres.NewAssistantStore(pool))
}

func definition(name string) ports.AssistantDefinition {
	return ports.AssistantDefinition{Name: name, Instructions: "请处理：{{content}}", Inputs: []ports.InputField{{Name: "content", Label: "内容", Type: "long_text", Required: true}}, OutputMode: "chat"}
}
func mutation(key string, revision int64) ports.Mutation {
	return ports.Mutation{IdempotencyKey: key, ExpectedRevision: revision}
}
func create(t *testing.T, s *application.AssistantService, a domain.Actor, key string) ports.AssistantDraft {
	t.Helper()
	d, err := s.Create(t.Context(), a, definition(key), mutation(key, 0))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestAssistantLifecycleKeepsPublishedVersionsAndIsolatesOwners(t *testing.T) {
	pool, s := setup(t)
	ctx := t.Context()
	d := create(t, s, user, "private")
	retry, err := s.Create(ctx, user, definition("private"), mutation("private", 0))
	if err != nil || retry.AssistantID != d.AssistantID {
		t.Fatalf("create replay: %+v %v", retry, err)
	}
	if _, err := s.Create(ctx, user, definition("changed"), mutation("private", 0)); !errors.Is(err, aierrors.ErrConflict) {
		t.Fatal("changed replay:", err)
	}
	for _, a := range []domain.Actor{peer, other, tenant, admin, super} {
		if _, err := s.GetDraft(ctx, a, d.AssistantID); !errors.Is(err, aierrors.ErrNotFound) {
			t.Fatalf("%+v read private: %v", a, err)
		}
		if _, err := s.UpdateDraft(ctx, a, d.AssistantID, definition("stolen"), mutation("edit", d.Revision)); !errors.Is(err, aierrors.ErrNotFound) {
			t.Fatalf("%+v edited private: %v", a, err)
		}
		list, err := s.List(ctx, a, ports.AssistantListQuery{})
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range list.Items {
			if item.ID == d.AssistantID {
				t.Fatal("list leaked private assistant")
			}
		}
	}
	published, err := s.SaveVersion(ctx, user, d.AssistantID, ports.PublishAssistant{ChangeNote: "v1"}, mutation("publish", d.Revision))
	if err != nil {
		t.Fatal(err)
	}
	edited, err := s.UpdateDraft(ctx, user, d.AssistantID, definition("new draft"), mutation("edit", published.Revision))
	if err != nil {
		t.Fatal(err)
	}
	current, err := s.Get(ctx, user, d.AssistantID)
	if err != nil || current.VersionID != published.VersionID || !current.HasUnpublishedChanges {
		t.Fatalf("draft changed publication: %+v %v", current, err)
	}
	versions, err := s.Versions(ctx, user, d.AssistantID, ports.PageRequest{})
	if err != nil || len(versions.Items) != 1 || versions.Items[0].Definition.Name != "private" {
		t.Fatalf("immutable history: %+v %v", versions, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE ai_assistant_versions SET definition='{}' WHERE id=$1`, published.VersionID); err == nil {
		t.Fatal("database allowed version content rewrite")
	}
	preview, err := s.Preview(ctx, user, d.AssistantID, map[string]string{"content": "{{content}}"})
	if err != nil || preview.Instructions != "请处理：{{content}}" {
		t.Fatalf("preview recursively interpreted user input: %+v %v", preview, err)
	}
	copy, err := s.Copy(ctx, user, d.AssistantID, mutation("copy", 0))
	if err != nil || copy.Definition.Name != "private 副本" {
		t.Fatalf("copy must use saved version: %+v %v", copy, err)
	}
	copy.Definition.Instructions = "独立指令"
	if _, err := s.UpdateDraft(ctx, user, copy.AssistantID, copy.Definition, mutation("edit-copy", 1)); err != nil {
		t.Fatal(err)
	}
	original, err := s.GetDraft(ctx, user, d.AssistantID)
	if err != nil || original.Definition.Instructions == "独立指令" {
		t.Fatal("copy changed original")
	}
	state, err := s.SetState(ctx, user, d.AssistantID, domain.StateDisabled, mutation("disable", edited.Revision))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveVersion(ctx, user, d.AssistantID, ports.PublishAssistant{}, mutation("publish-disabled", state.Revision)); !errors.Is(err, aierrors.ErrConflict) {
		t.Fatal("published disabled assistant:", err)
	}
	state, err = s.SetState(ctx, user, d.AssistantID, domain.StateArchived, mutation("archive", state.Revision))
	if err != nil {
		t.Fatal(err)
	}
	visible, err := s.List(ctx, user, ports.AssistantListQuery{})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range visible.Items {
		if item.ID == d.AssistantID {
			t.Fatal("archived assistant remained in the normal list")
		}
	}
	all, err := s.List(ctx, user, ports.AssistantListQuery{IncludeArchived: true})
	if err != nil {
		t.Fatal(err)
	}
	foundArchived := false
	for _, item := range all.Items {
		foundArchived = foundArchived || item.ID == d.AssistantID
	}
	if !foundArchived {
		t.Fatal("owner cannot find archived assistant for restoration")
	}
	state, err = s.SetState(ctx, user, d.AssistantID, domain.StateActive, mutation("restore", state.Revision))
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.SaveVersion(ctx, user, d.AssistantID, ports.PublishAssistant{}, mutation("publish-v2", state.Revision))
	if err != nil || second.VersionID == published.VersionID {
		t.Fatalf("publish v2: %+v %v", second, err)
	}
	versions, err = s.Versions(ctx, user, d.AssistantID, ports.PageRequest{})
	if err != nil || len(versions.Items) != 2 {
		t.Fatalf("history disappeared: %+v %v", versions, err)
	}
}

func TestAssistantConcurrentPublishingAndReplayAreAtomic(t *testing.T) {
	_, s := setup(t)
	d := create(t, s, user, "race")
	start := make(chan struct{})
	results := make(chan error, 8)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, err := s.SaveVersion(t.Context(), user, d.AssistantID, ports.PublishAssistant{}, mutation(fmt.Sprintf("publish-%d", i), 1))
			results <- err
		}(i)
	}
	close(start)
	wg.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
		} else if !errors.Is(err, aierrors.ErrConflict) {
			t.Fatal(err)
		}
	}
	if success != 1 {
		t.Fatalf("concurrent publishes succeeded %d times", success)
	}
	draft, err := s.GetDraft(t.Context(), user, d.AssistantID)
	if err != nil {
		t.Fatal(err)
	}
	draft, err = s.UpdateDraft(t.Context(), user, d.AssistantID, definition("v2"), mutation("new-draft", draft.Revision))
	if err != nil {
		t.Fatal(err)
	}
	ids := make(chan string, 8)
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out, err := s.SaveVersion(t.Context(), user, d.AssistantID, ports.PublishAssistant{}, mutation("same-key", draft.Revision))
			ids <- out.VersionID
			errs <- err
		}()
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	unique := map[string]bool{}
	for id := range ids {
		unique[id] = true
	}
	if len(unique) != 1 {
		t.Fatal("retry created multiple versions", unique)
	}
	v, err := s.Versions(t.Context(), user, d.AssistantID, ports.PageRequest{})
	if err != nil || len(v.Items) != 2 {
		t.Fatalf("version count: %+v %v", v, err)
	}
}

func TestAssistantCopyLicenseAndOwnedPagination(t *testing.T) {
	_, s := setup(t)
	ctx := t.Context()
	d := create(t, s, tenant, "tenant-template")
	p, err := s.SaveVersion(ctx, tenant, d.AssistantID, ports.PublishAssistant{}, mutation("pub", 1))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Copy(ctx, user, d.AssistantID, mutation("copy", 0)); !errors.Is(err, aierrors.ErrForbidden) {
		t.Fatal("copy license not enforced:", err)
	}
	draft, err := s.UpdateDraft(ctx, tenant, d.AssistantID, definition("licensed"), mutation("edit", p.Revision))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveVersion(ctx, tenant, d.AssistantID, ports.PublishAssistant{AllowCopy: true}, mutation("pub2", draft.Revision)); err != nil {
		t.Fatal(err)
	}
	copy, err := s.Copy(ctx, user, d.AssistantID, mutation("copy", 0))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Copy(ctx, other, d.AssistantID, mutation("copy", 0)); !errors.Is(err, aierrors.ErrNotFound) {
		t.Fatal("cross-tenant copy:", err)
	}
	for i := range 3 {
		create(t, s, user, fmt.Sprintf("list-%d", i))
	}
	seen := map[string]bool{}
	cursor := ""
	for range 5 {
		page, err := s.List(ctx, user, ports.AssistantListQuery{PageRequest: ports.PageRequest{Limit: 1, Cursor: cursor}})
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range page.Items {
			if seen[item.ID] || item.Source != "user" {
				t.Fatal("pagination duplicate or foreign owner")
			}
			seen[item.ID] = true
		}
		if page.NextCursor == "" {
			break
		}
		if _, err := s.List(ctx, peer, ports.AssistantListQuery{PageRequest: ports.PageRequest{Limit: 1, Cursor: page.NextCursor}}); !errors.Is(err, aierrors.ErrValidation) {
			t.Fatal("cursor crossed actor boundary", err)
		}
		cursor = page.NextCursor
	}
	if len(seen) != 4 || !seen[copy.AssistantID] {
		t.Fatal("pagination omitted owned resources", seen)
	}
}

func TestAssistantStorageConstraintsAndRollback(t *testing.T) {
	pool, s := setup(t)
	ctx := t.Context()
	a := create(t, s, user, "a")
	b := create(t, s, peer, "b")
	p, err := s.SaveVersion(ctx, peer, b.AssistantID, ports.PublishAssistant{}, mutation("pub", 1))
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`UPDATE ai_assistants SET tenant_id='t2' WHERE id=$1`,
		`UPDATE ai_assistants SET owner_user_id='tenant1' WHERE id=$1`,
	} {
		if _, err := pool.Exec(ctx, sql, a.AssistantID); err == nil {
			t.Fatal("database accepted invalid ownership")
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE ai_assistants SET current_version_id=$2 WHERE id=$1`, a.AssistantID, p.VersionID); err == nil {
		t.Fatal("database accepted another assistant's version")
	}
	ghost := domain.Actor{UserID: "missing-admin", Role: domain.RolePlatformAdmin}
	if _, err := s.Create(ctx, ghost, definition("rollback"), mutation("rollback", 0)); !errors.Is(err, aierrors.ErrNotFound) {
		t.Fatal("missing mutation actor:", err)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ai_assistants WHERE created_by='missing-admin'`).Scan(&count); err != nil || count != 0 {
		t.Fatal("failed replay persistence left business write", count, err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM iam_accounts WHERE user_id='u1'`); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ai_assistants WHERE id=$1`, a.AssistantID).Scan(&count); err != nil || count != 0 {
		t.Fatal("hard account delete left private template")
	}
}

func TestOfficialSeedsAreEditableAndNeverReseedAtStartup(t *testing.T) {
	pool, s := setup(t)
	ctx := t.Context()
	list, err := s.List(ctx, admin, ports.AssistantListQuery{})
	if err != nil || len(list.Items) != 6 {
		t.Fatalf("official seeds: %+v %v", list, err)
	}
	id := list.Items[0].ID
	d, err := s.GetDraft(ctx, admin, id)
	if err != nil {
		t.Fatal(err)
	}
	d.Definition.Name = "运营修改"
	if _, err := s.UpdateDraft(ctx, admin, id, d.Definition, mutation("seed-edit", d.Revision)); err != nil {
		t.Fatal(err)
	}
	restarted := application.NewAssistantService(postgres.NewAssistantStore(pool))
	d, err = restarted.GetDraft(ctx, admin, id)
	if err != nil || d.Definition.Name != "运营修改" {
		t.Fatal("startup overwrote seed")
	}
	if _, err := s.Copy(ctx, user, id, mutation("official", 0)); !errors.Is(err, aierrors.ErrNotFound) {
		t.Fatal("official template bypassed tenant enablement", err)
	}
}
