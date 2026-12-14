package application

import (
	"context"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	aierrors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

func submissionActor(actor domain.Actor) bool {
	return actor.Valid() && (actor.Role == domain.RoleCustomer || actor.Role == domain.RoleTenant)
}

func authorizedSubmission(ctx context.Context, tx ports.AssistantTx, actor domain.Actor, id string, lock bool) (ports.SubmissionRecord, error) {
	if !submissionActor(actor) {
		return ports.SubmissionRecord{}, aierrors.ErrForbidden
	}
	if _, err := uuid.Parse(id); err != nil {
		return ports.SubmissionRecord{}, aierrors.ErrNotFound
	}
	r, err := tx.GetSubmission(ctx, id, lock)
	if err != nil {
		return r, err
	}
	if r.TenantID != actor.TenantID || (actor.Role == domain.RoleCustomer && r.SubmitterID != actor.UserID) ||
		(actor.Role == domain.RoleTenant && r.State == ports.SubmissionWithdrawn) {
		return ports.SubmissionRecord{}, aierrors.ErrNotFound
	}
	return r, nil
}

func (s *AssistantService) Submit(ctx context.Context, actor domain.Actor, id string, m ports.Mutation) (ports.SubmissionView, error) {
	if !actor.Valid() || actor.Role != domain.RoleCustomer {
		return ports.SubmissionView{}, aierrors.ErrForbidden
	}
	return sharingMutation(s, ctx, actor, "assistant:"+id+":submit", m, struct{}{}, true,
		func(tx ports.AssistantTx, out ports.SubmissionView) error {
			_, err := authorizedSubmission(ctx, tx, actor, out.ID, false)
			return err
		}, func(tx ports.AssistantTx) (ports.SubmissionView, string, error) {
			source, err := ownedAssistant(ctx, tx, actor, id, true)
			if err != nil {
				return ports.SubmissionView{}, "", err
			}
			if err := CheckRevision(m.ExpectedRevision, source.Assistant.Revision); err != nil {
				return ports.SubmissionView{}, "", err
			}
			if source.Assistant.State != domain.StateActive {
				return ports.SubmissionView{}, "", aierrors.ErrConflict
			}
			if err := ValidateAssistantDefinition(source.Draft); err != nil {
				return ports.SubmissionView{}, "", err
			}
			r := ports.SubmissionRecord{
				SubmissionView: ports.SubmissionView{ID: uuid.NewString(), SubmitterID: actor.UserID, Definition: source.Draft, State: ports.SubmissionPending, Revision: 1, CreatedAt: time.Now().UTC()},
				TenantID:       actor.TenantID, SourceAssistantID: id, SourceRevision: source.Assistant.Revision,
			}
			if err := tx.InsertSubmission(ctx, r); err != nil {
				return ports.SubmissionView{}, "", err
			}
			return r.SubmissionView, id, nil
		})
}

func (s *AssistantService) Submissions(ctx context.Context, actor domain.Actor, request ports.SubmissionQuery) (ports.Page[ports.SubmissionView], error) {
	out := ports.Page[ports.SubmissionView]{Items: []ports.SubmissionView{}}
	if !submissionActor(actor) {
		return out, aierrors.ErrForbidden
	}
	switch request.State {
	case "", ports.SubmissionPending, ports.SubmissionApproved, ports.SubmissionRejected, ports.SubmissionWithdrawn:
	default:
		return out, aierrors.NewValidationError("state", "unsupported submission state")
	}
	scope, limit, position, err := assistantPage(actor, "assistant-submissions:"+string(request.State), request.PageRequest)
	if err != nil {
		return out, err
	}
	err = s.store.Transact(ctx, func(tx ports.AssistantTx) error {
		items, err := tx.ListSubmissions(ctx, actor, request.State, position, limit+1)
		if err != nil {
			return err
		}
		if len(items) > limit {
			last := items[limit-1]
			out.NextCursor, err = EncodeCursor(scope, PagePosition{CreatedAt: last.CreatedAt, ID: last.ID})
			if err != nil {
				return err
			}
			items = items[:limit]
		}
		for _, item := range items {
			out.Items = append(out.Items, item.SubmissionView)
		}
		return nil
	})
	return out, err
}

func (s *AssistantService) Submission(ctx context.Context, actor domain.Actor, id string) (ports.SubmissionView, error) {
	var out ports.SubmissionView
	err := s.store.Transact(ctx, func(tx ports.AssistantTx) error {
		r, err := authorizedSubmission(ctx, tx, actor, id, false)
		out = r.SubmissionView
		return err
	})
	return out, err
}

func (s *AssistantService) Withdraw(ctx context.Context, actor domain.Actor, id string, m ports.Mutation) (ports.SubmissionView, error) {
	if !actor.Valid() || actor.Role != domain.RoleCustomer {
		return ports.SubmissionView{}, aierrors.ErrForbidden
	}
	return sharingMutation(s, ctx, actor, "assistant-submission:"+id+":withdraw", m, struct{}{}, true,
		func(tx ports.AssistantTx, _ ports.SubmissionView) error {
			_, err := authorizedSubmission(ctx, tx, actor, id, false)
			return err
		}, func(tx ports.AssistantTx) (ports.SubmissionView, string, error) {
			r, err := authorizedSubmission(ctx, tx, actor, id, true)
			if err != nil {
				return ports.SubmissionView{}, "", err
			}
			if r.State != ports.SubmissionPending {
				return ports.SubmissionView{}, "", aierrors.ErrConflict
			}
			if err := CheckRevision(m.ExpectedRevision, r.Revision); err != nil {
				return ports.SubmissionView{}, "", err
			}
			r.State, r.Revision = ports.SubmissionWithdrawn, r.Revision+1
			if err := tx.UpdateSubmission(ctx, r); err != nil {
				return ports.SubmissionView{}, "", err
			}
			return r.SubmissionView, r.SourceAssistantID, nil
		})
}

func (s *AssistantService) Review(ctx context.Context, actor domain.Actor, id string, approve bool, input ports.ReviewInput, m ports.Mutation) (ports.SubmissionView, error) {
	if !actor.Valid() || actor.Role != domain.RoleTenant {
		return ports.SubmissionView{}, aierrors.ErrForbidden
	}
	if utf8.RuneCountInString(input.Note) > 500 || (!approve && strings.TrimSpace(input.Note) == "") {
		return ports.SubmissionView{}, aierrors.NewValidationError("note", "rejection requires a reason; at most 500 characters")
	}
	return sharingMutation(s, ctx, actor, "assistant-submission:"+id+":review:"+strconv.FormatBool(approve), m, input, true,
		func(tx ports.AssistantTx, _ ports.SubmissionView) error {
			_, err := authorizedSubmission(ctx, tx, actor, id, false)
			return err
		}, func(tx ports.AssistantTx) (ports.SubmissionView, string, error) {
			r, err := authorizedSubmission(ctx, tx, actor, id, true)
			if err != nil {
				return ports.SubmissionView{}, "", err
			}
			// A second approval, even with a different request key, returns the
			// original publication. It must never create a second tenant copy.
			if approve && r.State == ports.SubmissionApproved {
				return r.SubmissionView, r.ResultingAssistantID, nil
			}
			if r.State != ports.SubmissionPending {
				return ports.SubmissionView{}, "", aierrors.ErrConflict
			}
			if err := CheckRevision(m.ExpectedRevision, r.Revision); err != nil {
				return ports.SubmissionView{}, "", err
			}
			resourceID := r.SourceAssistantID
			r.State = ports.SubmissionRejected
			if approve {
				owner, err := assistantOwner(actor)
				if err != nil {
					return ports.SubmissionView{}, "", err
				}
				copy := newAssistant(actor, owner, r.Definition)
				if err := tx.Insert(ctx, copy); err != nil {
					return ports.SubmissionView{}, "", err
				}
				v := ports.AssistantVersionView{ID: uuid.NewString(), Number: 1, DraftRevision: 1, Definition: r.Definition, ChangeNote: input.Note, CreatedAt: time.Now().UTC()}
				if err := tx.InsertVersion(ctx, copy.Assistant.ID, v, actor.UserID); err != nil {
					return ports.SubmissionView{}, "", err
				}
				copy.Assistant.CurrentVersionID, copy.Assistant.AllowCopy = v.ID, input.AllowCopy
				copy.Assistant.Revision, copy.PublishedDraftRevision = 2, 1
				if err := tx.Update(ctx, copy); err != nil {
					return ports.SubmissionView{}, "", err
				}
				r.State, r.ResultingAssistantID = ports.SubmissionApproved, copy.Assistant.ID
				resourceID = copy.Assistant.ID
			}
			r.ReviewerID, r.ReviewNote, r.Revision = actor.UserID, input.Note, r.Revision+1
			if err := tx.UpdateSubmission(ctx, r); err != nil {
				return ports.SubmissionView{}, "", err
			}
			return r.SubmissionView, resourceID, nil
		})
}
