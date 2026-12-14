package postgres_test

import (
	"errors"
	"github.com/google/uuid"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	aierrors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace/adapters/postgres"
	"xiaodou/dai/internal/ai/workspace/application"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

func TestPresentationsOwnerOnlyCASHistoryAndReplay(t *testing.T) {
	pool, _ := setup(t)
	s := application.NewPresentationService(postgres.NewPresentationStore(pool))
	ctx := t.Context()
	raw, e := os.ReadFile("../../../../../apps/portal/public/presentation-samples/blueprint.json")
	if e != nil {
		t.Fatal(e)
	}
	in := ports.PresentationWrite{Document: string(raw)}
	first, e := s.SavePresentation(ctx, user, "", in, mutation("create-presentation", 0))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = pool.Exec(ctx, `UPDATE ai_workspace_presentation_versions SET title='changed' WHERE presentation_id=$1`, first.ID); e == nil {
		t.Fatal("history content must be immutable")
	}
	again, e := s.SavePresentation(ctx, user, "", in, mutation("create-presentation", 0))
	if e != nil || again.ID != first.ID {
		t.Fatal("duplicate create", again, e)
	}
	for _, a := range []domain.Actor{peer, other, tenant, admin, super} {
		if _, e = s.Presentation(ctx, a, first.ID, 0); e == nil {
			t.Fatal("private project visible", a)
		}
		if _, e = s.PresentationVersions(ctx, a, first.ID); e == nil {
			t.Fatal("private history visible", a)
		}
		if _, e = s.SavePresentation(ctx, a, first.ID, in, mutation(uuid.NewString(), first.Revision)); e == nil {
			t.Fatal("unauthorized write", a)
		}
	}
	var success atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, e := s.SavePresentation(ctx, user, first.ID, in, mutation(uuid.NewString(), 1))
			if e == nil {
				success.Add(1)
			} else if !errors.Is(e, aierrors.ErrConflict) {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
	if success.Load() != 1 {
		t.Fatal("CAS lost", success.Load())
	}
	for rev := int64(2); rev < 23; rev++ {
		if _, e = s.SavePresentation(ctx, user, first.ID, in, mutation(uuid.NewString(), rev)); e != nil {
			t.Fatal(e)
		}
	}
	versions, e := s.PresentationVersions(ctx, user, first.ID)
	if e != nil || len(versions) != 20 || versions[0].Revision != 23 {
		t.Fatal(versions, e)
	}
	if _, e = s.Presentation(ctx, user, first.ID, 1); !errors.Is(e, aierrors.ErrNotFound) {
		t.Fatal("history pruning", e)
	}
	if _, e = s.Presentation(ctx, user, first.ID, 4); e != nil {
		t.Fatal("retained history", e)
	}
	if _, e = pool.Exec(ctx, `UPDATE iam_accounts SET status='deleted' WHERE user_id=$1`, user.UserID); e != nil {
		t.Fatal(e)
	}
	var count int
	if e = pool.QueryRow(ctx, `SELECT count(*) FROM ai_workspace_presentations WHERE id=$1`, first.ID).Scan(&count); e != nil || count != 0 {
		t.Fatal("deleted user project retained", count, e)
	}
}
