package application

import (
	"errors"
	"testing"

	aierrors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

func TestCursorCannotBeReusedAcrossActorsOrQueries(t *testing.T) {
	scope, err := RequestScope(owner, "projects:active")
	if err != nil {
		t.Fatal(err)
	}
	position := PagePosition{CreatedAt: instant, ID: "project-a"}
	cursor, err := EncodeCursor(scope, position)
	if err != nil {
		t.Fatal(err)
	}
	limit, got, err := NormalizePage(ports.PageRequest{Cursor: cursor}, scope)
	if err != nil || limit != 20 || got == nil || !got.CreatedAt.Equal(position.CreatedAt) || got.ID != position.ID {
		t.Fatalf("page = %d, %+v, %v", limit, got, err)
	}
	for _, tc := range []struct {
		actor domain.Actor
		query string
	}{{peer, "projects:active"}, {outsider, "projects:active"}, {owner, "projects:deleted"}, {owner, "shared:active"}} {
		otherScope, err := RequestScope(tc.actor, tc.query)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := NormalizePage(ports.PageRequest{Cursor: cursor}, otherScope); !errors.Is(err, aierrors.ErrValidation) {
			t.Fatalf("cursor crossed boundary %+v: %v", tc, err)
		}
	}
	for _, request := range []ports.PageRequest{{Cursor: "not-a-cursor"}, {Limit: -1}, {Limit: 101}} {
		if _, _, err := NormalizePage(request, scope); !errors.Is(err, aierrors.ErrValidation) {
			t.Fatal(err)
		}
	}
	if _, err := RequestScope(domain.Actor{}, "projects"); !errors.Is(err, aierrors.ErrForbidden) {
		t.Fatal(err)
	}
}

func TestMutationValidationAndConflictDoNotExposeStoredData(t *testing.T) {
	if err := ValidateMutation(ports.Mutation{IdempotencyKey: "request-1", ExpectedRevision: 1}, true); err != nil {
		t.Fatal(err)
	}
	for _, mutation := range []ports.Mutation{{ExpectedRevision: 1}, {IdempotencyKey: "contains space", ExpectedRevision: 1}, {IdempotencyKey: "newline\n", ExpectedRevision: 1}, {IdempotencyKey: "key", ExpectedRevision: 0}} {
		if err := ValidateMutation(mutation, true); !errors.Is(err, aierrors.ErrValidation) {
			t.Fatal(err)
		}
	}
	if err := CheckRevision(10, 11); err != aierrors.ErrConflict {
		t.Fatalf("revision conflict must use generic sentinel: %v", err)
	}
	if err := CheckRevision(10, 10); err != nil {
		t.Fatal(err)
	}
	first, _ := RequestScope(owner, "assistant:a:publish")
	for _, tc := range []struct {
		actor     domain.Actor
		operation string
	}{{peer, "assistant:a:publish"}, {owner, "assistant:b:publish"}, {owner, "assistant:a:copy"}} {
		other, _ := RequestScope(tc.actor, tc.operation)
		if first == other {
			t.Fatal("idempotency scopes collided")
		}
	}
}

func TestSameIdempotencyKeyCannotReplayDifferentCommandOrRevision(t *testing.T) {
	mutation := ports.Mutation{IdempotencyKey: "retry-key", ExpectedRevision: 1}
	first, err := PrepareMutation(owner, "assistant:a:update", mutation, map[string]string{"name": "assistant", "description": "original"}, true)
	if err != nil {
		t.Fatal(err)
	}
	same, err := PrepareMutation(owner, "assistant:a:update", mutation, map[string]string{"description": "original", "name": "assistant"}, true)
	if err != nil || CheckReplay(same, first) != nil {
		t.Fatal("equivalent retry must replay")
	}
	different, err := PrepareMutation(owner, "assistant:a:update", mutation, map[string]string{"name": "changed"}, true)
	if err != nil || !errors.Is(CheckReplay(different, first), aierrors.ErrConflict) {
		t.Fatal("different payload must conflict")
	}
	mutation.ExpectedRevision = 2
	different, err = PrepareMutation(owner, "assistant:a:update", mutation, map[string]string{"description": "original", "name": "assistant"}, true)
	if err != nil || !errors.Is(CheckReplay(different, first), aierrors.ErrConflict) {
		t.Fatal("different revision must conflict")
	}
	if !errors.Is(CheckReplay(ports.MutationIdentity{}, ports.MutationIdentity{}), aierrors.ErrConflict) {
		t.Fatal("empty identity must fail closed")
	}
}
