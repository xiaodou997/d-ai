package postgres_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	aierrors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace/application"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

func publish(t *testing.T, s *application.AssistantService, a domain.Actor, d ports.AssistantDraft) ports.AssistantSummary {
	t.Helper()
	v, err := s.SaveVersion(t.Context(), a, d.AssistantID, ports.PublishAssistant{AllowCopy: true}, mutation(fmt.Sprintf("publish-%d", d.Revision), d.Revision))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestOfficialConsentPinsVersionsAndRevocationStopsDiscoveryAndCopy(t *testing.T) {
	pool, s := setup(t)
	ctx := t.Context()
	d := create(t, s, admin, "official-v1")
	v1 := publish(t, s, admin, d)
	catalog, err := s.Catalog(ctx, user, ports.PageRequest{})
	if err != nil || len(catalog.Items) != 0 {
		t.Fatalf("default enablement: %+v %v", catalog, err)
	}
	settings := ports.OfficialSettingsInput{Enabled: true, AcceptedVersionID: v1.VersionID}
	on, err := s.SetOfficialSettings(ctx, tenant, strings.ToUpper(d.AssistantID), settings, mutation("enable", 0))
	if err != nil || !on.Usable || on.Revision != 1 {
		t.Fatalf("enable: %+v %v", on, err)
	}
	for _, a := range []domain.Actor{user, admin, super} {
		if _, err := s.SetOfficialSettings(ctx, a, d.AssistantID, settings, mutation("invalid-role", 0)); !errors.Is(err, aierrors.ErrForbidden) {
			t.Fatalf("role %v: %v", a, err)
		}
	}
	if _, err := s.SetOfficialSettings(ctx, tenant, d.AssistantID, settings, mutation("stale", 0)); !errors.Is(err, aierrors.ErrConflict) {
		t.Fatal("lost update", err)
	}
	d2, err := s.UpdateDraft(ctx, admin, d.AssistantID, definition("official-v2"), mutation("edit", v1.Revision))
	if err != nil {
		t.Fatal(err)
	}
	v2 := publish(t, s, admin, d2)
	list, err := s.OfficialAssistants(ctx, tenant, ports.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, item := range list.Items {
		if item.ID == d.AssistantID {
			found = true
			if !item.UpdateAvailable || !item.Usable || item.AcceptedVersionID != v1.VersionID || item.LatestVersionID != v2.VersionID {
				t.Fatalf("upgrade indication: %+v", item)
			}
		}
	}
	if !found {
		t.Fatal("missing official assistant")
	}
	catalog, err = s.Catalog(ctx, user, ports.PageRequest{})
	if err != nil || len(catalog.Items) != 1 || catalog.Items[0].VersionID != v1.VersionID || catalog.Items[0].Name != "official-v1" {
		t.Fatalf("implicit upgrade: %+v %v", catalog, err)
	}
	raw, _ := json.Marshal(catalog)
	if strings.Contains(string(raw), "instructions") || strings.Contains(string(raw), "请处理") {
		t.Fatal("catalog exposed system instructions")
	}
	copy, err := s.Copy(ctx, user, strings.ToUpper(d.AssistantID), mutation("copy-v1", 0))
	if err != nil || copy.Definition.Name != "official-v1 副本" {
		t.Fatalf("copy ignored pinned version: %+v %v", copy, err)
	}
	otherCatalog, err := s.Catalog(ctx, other, ports.PageRequest{})
	if err != nil || len(otherCatalog.Items) != 0 {
		t.Fatalf("enablement escaped tenant: %+v %v", otherCatalog, err)
	}
	if _, err := s.SetOfficialSettings(ctx, tenant, d.AssistantID, ports.OfficialSettingsInput{Enabled: true, AcceptedVersionID: "48b00000-0000-4000-8000-000000000001"}, mutation("wrong-parent", 1)); !errors.Is(err, aierrors.ErrNotFound) {
		t.Fatal("accepted other assistant version", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE ai_assistant_tenant_settings SET accepted_version_id='48b00000-0000-4000-8000-000000000001' WHERE assistant_id=$1`, d.AssistantID); err == nil {
		t.Fatal("DB accepted wrong version parent")
	}
	revoked, err := s.RevokeVersion(ctx, admin, d.AssistantID, v1.VersionID, mutation("revoke-v1", v2.Revision))
	if err != nil {
		t.Fatal(err)
	}
	catalog, err = s.Catalog(ctx, user, ports.PageRequest{})
	if err != nil || len(catalog.Items) != 0 {
		t.Fatal("revoked pinned version stayed discoverable", catalog, err)
	}
	if _, err := s.Copy(ctx, user, d.AssistantID, mutation("copy-revoked", 0)); !errors.Is(err, aierrors.ErrNotFound) {
		t.Fatal("copied revoked version", err)
	}
	if _, err := s.SetOfficialSettings(ctx, tenant, d.AssistantID, settings, mutation("enable-revoked", 1)); !errors.Is(err, aierrors.ErrConflict) {
		t.Fatal("accepted revoked version", err)
	}
	on, err = s.SetOfficialSettings(ctx, tenant, d.AssistantID, ports.OfficialSettingsInput{Enabled: true, AcceptedVersionID: v2.VersionID}, mutation("upgrade", 1))
	if err != nil || !on.Usable || on.UpdateAvailable || on.Revision != 2 {
		t.Fatalf("explicit upgrade: %+v %v", on, err)
	}
	if _, err := s.RevokeVersion(ctx, admin, d.AssistantID, v2.VersionID, mutation("revoke-current", revoked.Revision)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetOfficialSettings(ctx, tenant, d.AssistantID, ports.OfficialSettingsInput{Enabled: false}, mutation("disable-revoked", 2)); err != nil {
		t.Fatal("cannot disable revoked", err)
	}
}

func TestDistributionRemovalClearsConsentAndCannotBeBypassedByReplay(t *testing.T) {
	_, s := setup(t)
	ctx := t.Context()
	v := publish(t, s, admin, create(t, s, admin, "distribution"))
	settings := ports.OfficialSettingsInput{Enabled: true, AcceptedVersionID: v.VersionID}
	for _, a := range []domain.Actor{tenant, tenant2} {
		if _, err := s.SetOfficialSettings(ctx, a, v.ID, settings, mutation("enable", 0)); err != nil {
			t.Fatal(err)
		}
	}
	selected := ports.DistributionInput{Audience: domain.AudienceSelectedTenants, TenantIDs: []string{"t2"}}
	dist, err := s.SetDistribution(ctx, admin, v.ID, selected, mutation("restrict", v.Revision))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetOfficialSettings(ctx, tenant, v.ID, settings, mutation("enable", 0)); !errors.Is(err, aierrors.ErrNotFound) {
		t.Fatal("replay bypassed removed grant", err)
	}
	list, err := s.OfficialAssistants(ctx, tenant, ports.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range list.Items {
		if item.ID == v.ID {
			t.Fatal("unauthorized official assistant listed")
		}
	}
	for _, a := range []domain.Actor{user, other} {
		catalog, err := s.Catalog(ctx, a, ports.PageRequest{})
		if err != nil {
			t.Fatal(err)
		}
		want := 0
		if a == other {
			want = 1
		}
		if len(catalog.Items) != want {
			t.Fatalf("cross-tenant distribution %+v: %+v", a, catalog)
		}
	}
	if _, err := s.SetDistribution(ctx, admin, v.ID, ports.DistributionInput{Audience: domain.AudienceSelectedTenants, TenantIDs: []string{"missing"}}, mutation("bad-tenant", dist.Revision)); err == nil {
		t.Fatal("accepted nonexistent tenant")
	}
	current, err := s.Distribution(ctx, admin, v.ID)
	if err != nil || current.Revision != dist.Revision || len(current.TenantIDs) != 1 || current.TenantIDs[0] != "t2" {
		t.Fatal("failed mutation wasn't atomic", current, err)
	}
	all, err := s.SetDistribution(ctx, admin, v.ID, ports.DistributionInput{Audience: domain.AudienceAllTenants}, mutation("all", dist.Revision))
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := s.Catalog(ctx, user, ports.PageRequest{})
	if err != nil || len(catalog.Items) != 0 {
		t.Fatal("regrant silently reenabled", catalog, err)
	}
	on, err := s.SetOfficialSettings(ctx, tenant, v.ID, settings, mutation("consent-again", 2))
	if err != nil || !on.Usable {
		t.Fatal("fresh consent", on, err)
	}
	if _, err := s.SetDistribution(ctx, admin, v.ID, ports.DistributionInput{Audience: domain.AudienceSelectedTenants}, mutation("none", all.Revision)); err != nil {
		t.Fatal(err)
	}
	for _, a := range []domain.Actor{user, other} {
		c, err := s.Catalog(ctx, a, ports.PageRequest{})
		if err != nil || len(c.Items) != 0 {
			t.Fatal("empty selection did not revoke all", c, err)
		}
	}
}

func TestPublishedCatalogAppliesScopeBeforePagination(t *testing.T) {
	_, s := setup(t)
	ctx := t.Context()
	private := publish(t, s, user, create(t, s, user, "mine"))
	shared := publish(t, s, tenant, create(t, s, tenant, "tenant-published"))
	publish(t, s, peer, create(t, s, peer, "peer-secret"))
	publish(t, s, tenant2, create(t, s, tenant2, "other-secret"))
	if _, err := s.UpdateDraft(ctx, tenant, shared.ID, definition("unpublished-secret"), mutation("draft", shared.Revision)); err != nil {
		t.Fatal(err)
	}
	first, err := s.Catalog(ctx, user, ports.PageRequest{Limit: 1})
	if err != nil || len(first.Items) != 1 || first.NextCursor == "" || first.Items[0].ID != shared.ID || first.Items[0].Name != "tenant-published" {
		t.Fatal(first, err)
	}
	second, err := s.Catalog(ctx, user, ports.PageRequest{Limit: 1, Cursor: first.NextCursor})
	if err != nil || len(second.Items) != 1 || second.Items[0].ID != private.ID || second.NextCursor != "" {
		t.Fatal(second, err)
	}
	if _, err := s.Catalog(ctx, peer, ports.PageRequest{Cursor: first.NextCursor}); err == nil {
		t.Fatal("cursor reused by peer")
	}
	if _, err := s.Catalog(ctx, admin, ports.PageRequest{}); !errors.Is(err, aierrors.ErrForbidden) {
		t.Fatal("admin discovery", err)
	}
}

func TestSubmissionSnapshotApprovalIsScopedAtomicAndIdempotent(t *testing.T) {
	pool, s := setup(t)
	ctx := t.Context()
	d := create(t, s, user, "submitted-snapshot")
	sub, err := s.Submit(ctx, user, d.AssistantID, mutation("submit", d.Revision))
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.Submit(ctx, user, d.AssistantID, mutation("submit", d.Revision))
	if err != nil || again.ID != sub.ID {
		t.Fatal("submit replay", again, err)
	}
	if _, err := s.UpdateDraft(ctx, user, d.AssistantID, definition("private-new-draft"), mutation("edit", d.Revision)); err != nil {
		t.Fatal(err)
	}
	for _, a := range []domain.Actor{peer, other, tenant2, admin, super} {
		_, err := s.Submission(ctx, a, sub.ID)
		want := aierrors.ErrNotFound
		if a.IsPlatform() {
			want = aierrors.ErrForbidden
		}
		if !errors.Is(err, want) {
			t.Fatalf("snapshot leaked to %+v: %v", a, err)
		}
	}
	if _, err := s.GetDraft(ctx, tenant, d.AssistantID); !errors.Is(err, aierrors.ErrNotFound) {
		t.Fatal("reviewer read source draft", err)
	}
	snapshot, err := s.Submission(ctx, tenant, sub.ID)
	if err != nil || snapshot.Definition.Name != "submitted-snapshot" {
		t.Fatal("mutable snapshot", snapshot, err)
	}
	raw, _ := json.Marshal(snapshot)
	if strings.Contains(string(raw), d.AssistantID) || strings.Contains(string(raw), "source_assistant_id") {
		t.Fatal("snapshot exposes private source link")
	}
	if _, err := pool.Exec(ctx, `UPDATE ai_assistant_submissions SET definition_snapshot='{}' WHERE id=$1`, sub.ID); err == nil {
		t.Fatal("DB allowed snapshot mutation")
	}
	if _, err := pool.Exec(ctx, `UPDATE ai_assistant_submissions SET submitter_id='u2' WHERE id=$1`, sub.ID); err == nil {
		t.Fatal("DB allowed owner reassignment")
	}
	if _, err := pool.Exec(ctx, `INSERT INTO ai_assistant_submissions(source_assistant_id,tenant_id,submitter_id,source_revision,definition_snapshot) VALUES($1,'t2','u3',1,'{}')`, d.AssistantID); err == nil {
		t.Fatal("DB allowed cross-tenant source binding")
	}
	if _, err := pool.Exec(ctx, `INSERT INTO ai_assistant_submissions(source_assistant_id,tenant_id,submitter_id,source_revision,definition_snapshot) VALUES($1,'t1','u2',1,'{}')`, d.AssistantID); err == nil {
		t.Fatal("DB allowed another user as source owner")
	}
	var wg sync.WaitGroup
	results := make(chan ports.SubmissionView, 8)
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r, err := s.Review(ctx, tenant, sub.ID, true, ports.ReviewInput{AllowCopy: true}, mutation(fmt.Sprintf("approve-%d", i), 1))
			results <- r
			errs <- err
		}(i)
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var id string
	for r := range results {
		if r.State != ports.SubmissionApproved || r.Revision != 2 || r.ResultingAssistantID == "" {
			t.Fatal(r)
		}
		if id != "" && id != r.ResultingAssistantID {
			t.Fatal("approval created duplicate copies")
		}
		id = r.ResultingAssistantID
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ai_assistants WHERE owner_scope='tenant'`).Scan(&count); err != nil || count != 1 {
		t.Fatal("duplicate tenant copies", count, err)
	}
	catalog, err := s.Catalog(ctx, peer, ports.PageRequest{})
	if err != nil || len(catalog.Items) != 1 || catalog.Items[0].ID != id || catalog.Items[0].Name != "submitted-snapshot" {
		t.Fatal("approved copy not published from snapshot", catalog, err)
	}
	if _, err := s.Review(ctx, tenant, sub.ID, true, ports.ReviewInput{Note: "different"}, mutation("approve-0", 1)); !errors.Is(err, aierrors.ErrConflict) {
		t.Fatal("changed replay accepted", err)
	}
	if _, err := s.Withdraw(ctx, user, sub.ID, mutation("late-withdraw", 2)); !errors.Is(err, aierrors.ErrConflict) {
		t.Fatal("withdrew approved snapshot", err)
	}
	if _, err := s.Review(ctx, tenant, sub.ID, false, ports.ReviewInput{Note: "late"}, mutation("late-reject", 2)); !errors.Is(err, aierrors.ErrConflict) {
		t.Fatal("reversed final decision", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM ai_assistants WHERE id=$1`, d.AssistantID); err != nil {
		t.Fatal(err)
	}
	catalog, err = s.Catalog(ctx, peer, ports.PageRequest{})
	if err != nil || len(catalog.Items) != 1 || catalog.Items[0].ID != id {
		t.Fatal("source deletion removed independent copy", catalog, err)
	}
	if _, err := s.Submission(ctx, tenant, sub.ID); !errors.Is(err, aierrors.ErrNotFound) {
		t.Fatal("source cleanup retained snapshot", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM iam_accounts WHERE tenant_id='t1'; DELETE FROM iam_tenants WHERE tenant_id='t1'`); err != nil {
		t.Fatal("tenant cleanup", err)
	}
}

func TestSubmissionWithdrawalReviewRaceAndRejection(t *testing.T) {
	_, s := setup(t)
	ctx := t.Context()
	d := create(t, s, user, "race")
	for i := 0; i < 6; i++ {
		sub, err := s.Submit(ctx, user, d.AssistantID, mutation(fmt.Sprintf("submit-%d", i), 1))
		if err != nil {
			t.Fatal(err)
		}
		start := make(chan struct{})
		errs := make(chan error, 2)
		go func() {
			<-start
			_, err := s.Review(ctx, tenant, sub.ID, true, ports.ReviewInput{}, mutation("approve", 1))
			errs <- err
		}()
		go func() { <-start; _, err := s.Withdraw(ctx, user, sub.ID, mutation("withdraw", 1)); errs <- err }()
		close(start)
		a, b := <-errs, <-errs
		if (a == nil) == (b == nil) {
			t.Fatal("race must have one winner", a, b)
		}
		loser := a
		if loser == nil {
			loser = b
		}
		if !errors.Is(loser, aierrors.ErrConflict) && !errors.Is(loser, aierrors.ErrNotFound) {
			t.Fatal("unexpected race error", loser)
		}
		result, err := s.Submission(ctx, user, sub.ID)
		if err != nil {
			t.Fatal(err)
		}
		if result.State == ports.SubmissionWithdrawn {
			if _, err := s.Submission(ctx, tenant, sub.ID); !errors.Is(err, aierrors.ErrNotFound) {
				t.Fatal("reviewer read withdrawn snapshot", err)
			}
		} else if result.State != ports.SubmissionApproved {
			t.Fatal("unfinished race", result)
		}
	}
	sub, err := s.Submit(ctx, user, d.AssistantID, mutation("reject-me", 1))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Review(ctx, tenant, sub.ID, false, ports.ReviewInput{}, mutation("empty-reason", 1)); err == nil {
		t.Fatal("empty rejection reason accepted")
	}
	rejected, err := s.Review(ctx, tenant, sub.ID, false, ports.ReviewInput{Note: "请补充用途"}, mutation("reject", 1))
	if err != nil || rejected.State != ports.SubmissionRejected || rejected.ResultingAssistantID != "" {
		t.Fatal(rejected, err)
	}
	page, err := s.Submissions(ctx, tenant, ports.SubmissionQuery{PageRequest: ports.PageRequest{Limit: 1}, State: ports.SubmissionRejected})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != sub.ID {
		t.Fatal("scoped filter", page, err)
	}
	if _, err := s.Submissions(ctx, other, ports.SubmissionQuery{}); err != nil {
		t.Fatal(err)
	}
	withdrawn, err := s.Submissions(ctx, tenant, ports.SubmissionQuery{State: ports.SubmissionWithdrawn})
	if err != nil || len(withdrawn.Items) != 0 {
		t.Fatal("withdrawn list leaked", withdrawn, err)
	}
}

func TestApprovalRollsBackPublicationDecisionAndMutationTogether(t *testing.T) {
	pool, s := setup(t)
	ctx := t.Context()
	d := create(t, s, user, "atomic")
	sub, err := s.Submit(ctx, user, d.AssistantID, mutation("submit", 1))
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `CREATE FUNCTION fail_review_version() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected write failure' USING ERRCODE='23514'; END $$;
 CREATE TRIGGER fail_review_version BEFORE INSERT ON ai_assistant_versions FOR EACH ROW EXECUTE FUNCTION fail_review_version();`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Review(ctx, tenant, sub.ID, true, ports.ReviewInput{}, mutation("approve", 1)); err == nil {
		t.Fatal("failure injection missed")
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ai_assistants WHERE owner_scope='tenant'`).Scan(&count); err != nil || count != 0 {
		t.Fatal("orphan publication after rollback", count, err)
	}
	current, err := s.Submission(ctx, user, sub.ID)
	if err != nil || current.State != ports.SubmissionPending || current.Revision != 1 {
		t.Fatal("decision survived rollback", current, err)
	}
	if _, err := pool.Exec(ctx, `DROP TRIGGER fail_review_version ON ai_assistant_versions`); err != nil {
		t.Fatal(err)
	}
	approved, err := s.Review(ctx, tenant, sub.ID, true, ports.ReviewInput{}, mutation("approve", 1))
	if err != nil || approved.State != ports.SubmissionApproved {
		t.Fatal("failed request was cached", approved, err)
	}
}
