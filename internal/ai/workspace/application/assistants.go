package application

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"xiaodou/dai/internal/ai/core/identity"
	aierrors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

type AssistantService struct{ store ports.AssistantStore }

func NewAssistantService(store ports.AssistantStore) *AssistantService {
	return &AssistantService{store: store}
}

var _ ports.AssistantCommands = (*AssistantService)(nil)
var _ ports.AssistantQueries = (*AssistantService)(nil)

func assistantOwner(actor domain.Actor) (domain.Ownership, error) {
	scope := identity.ScopeUser
	if actor.IsPlatform() {
		scope = identity.ScopePlatform
	} else if actor.Role == domain.RoleTenant {
		scope = identity.ScopeTenant
	}
	return CreationOwner(actor, domain.KindAssistant, scope)
}

func newAssistant(actor domain.Actor, owner domain.Ownership, definition ports.AssistantDefinition) ports.AssistantRecord {
	audience := domain.AudiencePrivate
	if owner.Scope == identity.ScopePlatform {
		audience = domain.AudienceAllTenants
	} else if owner.Scope == identity.ScopeTenant {
		audience = domain.AudienceTenant
	}
	return ports.AssistantRecord{
		Assistant: domain.Assistant{Resource: domain.Resource{ID: uuid.NewString(), Kind: domain.KindAssistant, Owner: owner, State: domain.StateActive}, Audience: audience, Revision: 1},
		Draft:     definition, DraftRevision: 1, CreatedAt: time.Now().UTC(), CreatedBy: actor.UserID, UpdatedBy: actor.UserID,
	}
}

func draftView(r ports.AssistantRecord) ports.AssistantDraft {
	return ports.AssistantDraft{AssistantID: r.Assistant.ID, Revision: r.Assistant.Revision, DraftRevision: r.DraftRevision, Definition: r.Draft}
}
func summaryView(r ports.AssistantRecord) ports.AssistantSummary {
	return ports.AssistantSummary{ID: r.Assistant.ID, Name: r.Draft.Name, Description: r.Draft.Description, Source: string(r.Assistant.Owner.Scope), VersionID: r.Assistant.CurrentVersionID,
		AllowCopy: r.Assistant.AllowCopy, CanCopy: r.Assistant.CurrentVersionID != "", State: r.Assistant.State, Revision: r.Assistant.Revision, HasUnpublishedChanges: r.DraftRevision != r.PublishedDraftRevision}
}

type assistantMutationResult struct {
	ResourceID string                 `json:"resource_id"`
	Draft      ports.AssistantDraft   `json:"draft"`
	Summary    ports.AssistantSummary `json:"summary"`
}

func (s *AssistantService) mutate(ctx context.Context, actor domain.Actor, operation string, m ports.Mutation, payload any, revision bool, apply func(ports.AssistantTx) (assistantMutationResult, error)) (assistantMutationResult, error) {
	key, err := PrepareMutation(actor, operation, m, payload, revision)
	if err != nil {
		return assistantMutationResult{}, err
	}
	var result assistantMutationResult
	err = s.store.Transact(ctx, func(tx ports.AssistantTx) error {
		stored, err := tx.LockMutation(ctx, key)
		if err != nil {
			return err
		}
		if stored != nil {
			if err := CheckReplay(key, stored.Identity); err != nil {
				return err
			}
			r, err := tx.Get(ctx, stored.ResourceID, false)
			if err != nil {
				return err
			}
			if err := AuthorizeOwned(actor, ActionManage, r.Assistant.Resource); err != nil {
				return err
			}
			return json.Unmarshal(stored.Result, &result)
		}
		result, err = apply(tx)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(result)
		if err != nil {
			return err
		}
		return tx.RecordMutation(ctx, actor, ports.StoredMutation{Identity: key, ResourceID: result.ResourceID, Result: raw})
	})
	return result, err
}

func (s *AssistantService) Create(ctx context.Context, actor domain.Actor, definition ports.AssistantDefinition, m ports.Mutation) (ports.AssistantDraft, error) {
	owner, err := assistantOwner(actor)
	if err != nil {
		return ports.AssistantDraft{}, err
	}
	if err := ValidateAssistantDefinition(definition); err != nil {
		return ports.AssistantDraft{}, err
	}
	result, err := s.mutate(ctx, actor, "assistant:create", m, definition, false, func(tx ports.AssistantTx) (assistantMutationResult, error) {
		r := newAssistant(actor, owner, definition)
		if err := tx.Insert(ctx, r); err != nil {
			return assistantMutationResult{}, err
		}
		return assistantMutationResult{ResourceID: r.Assistant.ID, Draft: draftView(r)}, nil
	})
	return result.Draft, err
}

func ownedAssistant(ctx context.Context, tx ports.AssistantTx, actor domain.Actor, id string, lock bool) (ports.AssistantRecord, error) {
	if !actor.Valid() {
		return ports.AssistantRecord{}, aierrors.ErrForbidden
	}
	if _, err := uuid.Parse(id); err != nil {
		return ports.AssistantRecord{}, aierrors.ErrNotFound
	}
	r, err := tx.Get(ctx, id, lock)
	if err != nil {
		return r, err
	}
	return r, AuthorizeOwned(actor, ActionManage, r.Assistant.Resource)
}

func (s *AssistantService) UpdateDraft(ctx context.Context, actor domain.Actor, id string, definition ports.AssistantDefinition, m ports.Mutation) (ports.AssistantDraft, error) {
	if err := ValidateAssistantDefinition(definition); err != nil {
		return ports.AssistantDraft{}, err
	}
	result, err := s.mutate(ctx, actor, "assistant:"+id+":draft", m, definition, true, func(tx ports.AssistantTx) (assistantMutationResult, error) {
		r, err := ownedAssistant(ctx, tx, actor, id, true)
		if err != nil {
			return assistantMutationResult{}, err
		}
		if err := CheckRevision(m.ExpectedRevision, r.Assistant.Revision); err != nil {
			return assistantMutationResult{}, err
		}
		r.Draft = definition
		r.DraftRevision++
		r.Assistant.Revision++
		r.UpdatedBy = actor.UserID
		if err := tx.Update(ctx, r); err != nil {
			return assistantMutationResult{}, err
		}
		return assistantMutationResult{ResourceID: id, Draft: draftView(r)}, nil
	})
	return result.Draft, err
}

func (s *AssistantService) SaveVersion(ctx context.Context, actor domain.Actor, id string, input ports.PublishAssistant, m ports.Mutation) (ports.AssistantSummary, error) {
	if utf8.RuneCountInString(input.ChangeNote) > 500 {
		return ports.AssistantSummary{}, aierrors.NewValidationError("change_note", "at most 500 characters")
	}
	result, err := s.mutate(ctx, actor, "assistant:"+id+":publish", m, input, true, func(tx ports.AssistantTx) (assistantMutationResult, error) {
		r, err := ownedAssistant(ctx, tx, actor, id, true)
		if err != nil {
			return assistantMutationResult{}, err
		}
		if err := CheckRevision(m.ExpectedRevision, r.Assistant.Revision); err != nil {
			return assistantMutationResult{}, err
		}
		if r.Assistant.State != domain.StateActive || r.DraftRevision == r.PublishedDraftRevision {
			return assistantMutationResult{}, aierrors.ErrConflict
		}
		if err := ValidateAssistantDefinition(r.Draft); err != nil {
			return assistantMutationResult{}, err
		}
		v := ports.AssistantVersionView{ID: uuid.NewString(), Number: r.Version.Number + 1, DraftRevision: r.DraftRevision, Definition: r.Draft, ChangeNote: input.ChangeNote, CreatedAt: time.Now().UTC()}
		if err := tx.InsertVersion(ctx, id, v, actor.UserID); err != nil {
			return assistantMutationResult{}, err
		}
		r.Assistant.CurrentVersionID = v.ID
		r.Assistant.AllowCopy = input.AllowCopy
		r.Assistant.Revision++
		r.PublishedDraftRevision = r.DraftRevision
		r.UpdatedBy = actor.UserID
		if err := tx.Update(ctx, r); err != nil {
			return assistantMutationResult{}, err
		}
		return assistantMutationResult{ResourceID: id, Summary: summaryView(r)}, nil
	})
	return result.Summary, err
}

func (s *AssistantService) Copy(ctx context.Context, actor domain.Actor, id string, m ports.Mutation) (ports.AssistantDraft, error) {
	owner, err := assistantOwner(actor)
	if err != nil {
		return ports.AssistantDraft{}, err
	}
	if _, err := uuid.Parse(id); err != nil {
		return ports.AssistantDraft{}, aierrors.ErrNotFound
	}
	result, err := s.mutate(ctx, actor, "assistant:"+id+":copy", m, struct{}{}, false, func(tx ports.AssistantTx) (assistantMutationResult, error) {
		source, err := tx.Get(ctx, id, true)
		if err != nil {
			return assistantMutationResult{}, err
		}
		var access domain.OfficialAccess
		if source.Assistant.Owner.Scope == identity.ScopePlatform && !actor.IsPlatform() {
			setting, granted, err := tx.OfficialAccess(ctx, source.Assistant.ID, actor.TenantID)
			if err != nil {
				return assistantMutationResult{}, err
			}
			access = officialAccess(setting, granted)
			if setting.AcceptedVersionID != "" {
				source.Version, source.Published, err = tx.Version(ctx, source.Assistant.ID, setting.AcceptedVersionID)
				if err != nil {
					return assistantMutationResult{}, err
				}
			}
		}
		if err := AuthorizeAssistantDefinition(actor, source.Assistant, source.Version, access); err != nil {
			return assistantMutationResult{}, err
		}
		definition := source.Published
		name := []rune(definition.Name)
		if len(name) > 76 {
			name = name[:76]
		}
		definition.Name = string(name) + " 副本"
		r := newAssistant(actor, owner, definition)
		if err := tx.Insert(ctx, r); err != nil {
			return assistantMutationResult{}, err
		}
		return assistantMutationResult{ResourceID: r.Assistant.ID, Draft: draftView(r)}, nil
	})
	return result.Draft, err
}

func (s *AssistantService) SetState(ctx context.Context, actor domain.Actor, id string, state domain.State, m ports.Mutation) (ports.AssistantSummary, error) {
	if state != domain.StateActive && state != domain.StateDisabled && state != domain.StateArchived {
		return ports.AssistantSummary{}, aierrors.NewValidationError("state", "unsupported assistant state")
	}
	result, err := s.mutate(ctx, actor, "assistant:"+id+":state", m, state, true, func(tx ports.AssistantTx) (assistantMutationResult, error) {
		r, err := ownedAssistant(ctx, tx, actor, id, true)
		if err != nil {
			return assistantMutationResult{}, err
		}
		if err := CheckRevision(m.ExpectedRevision, r.Assistant.Revision); err != nil {
			return assistantMutationResult{}, err
		}
		if state == domain.StateActive && r.Version.RevokedAt != nil {
			return assistantMutationResult{}, aierrors.ErrConflict
		}
		r.Assistant.State = state
		r.Assistant.Revision++
		r.UpdatedBy = actor.UserID
		if err := tx.Update(ctx, r); err != nil {
			return assistantMutationResult{}, err
		}
		return assistantMutationResult{ResourceID: id, Summary: summaryView(r)}, nil
	})
	return result.Summary, err
}

func (s *AssistantService) get(ctx context.Context, actor domain.Actor, id string) (ports.AssistantRecord, error) {
	var r ports.AssistantRecord
	err := s.store.Transact(ctx, func(tx ports.AssistantTx) error {
		var err error
		r, err = ownedAssistant(ctx, tx, actor, id, false)
		return err
	})
	return r, err
}
func (s *AssistantService) Get(ctx context.Context, actor domain.Actor, id string) (ports.AssistantSummary, error) {
	r, err := s.get(ctx, actor, id)
	return summaryView(r), err
}
func (s *AssistantService) GetDraft(ctx context.Context, actor domain.Actor, id string) (ports.AssistantDraft, error) {
	r, err := s.get(ctx, actor, id)
	return draftView(r), err
}
func (s *AssistantService) Preview(ctx context.Context, actor domain.Actor, id string, values map[string]string) (ports.AssistantPreview, error) {
	r, err := s.get(ctx, actor, id)
	if err != nil {
		return ports.AssistantPreview{}, err
	}
	return RenderAssistantPreview(r.Draft, values)
}

func assistantPage(actor domain.Actor, operation string, request ports.PageRequest) (string, int, *ports.AssistantPosition, error) {
	scope, err := RequestScope(actor, operation)
	if err != nil {
		return "", 0, nil, err
	}
	limit, position, err := NormalizePage(request, scope)
	if err != nil {
		return "", 0, nil, err
	}
	if position == nil {
		return scope, limit, nil, nil
	}
	if _, err := uuid.Parse(position.ID); err != nil {
		return "", 0, nil, aierrors.NewValidationError("cursor", "invalid position")
	}
	return scope, limit, &ports.AssistantPosition{CreatedAt: position.CreatedAt, ID: position.ID}, nil
}

func (s *AssistantService) List(ctx context.Context, actor domain.Actor, request ports.AssistantListQuery) (ports.Page[ports.AssistantSummary], error) {
	out := ports.Page[ports.AssistantSummary]{Items: []ports.AssistantSummary{}}
	owner, err := assistantOwner(actor)
	if err != nil {
		return out, err
	}
	scope, limit, position, err := assistantPage(actor, "assistants:owned:"+strconv.FormatBool(request.IncludeArchived), request.PageRequest)
	if err != nil {
		return out, err
	}
	err = s.store.Transact(ctx, func(tx ports.AssistantTx) error {
		items, err := tx.ListOwned(ctx, owner, position, limit+1, request.IncludeArchived)
		if err != nil {
			return err
		}
		if len(items) > limit {
			last := items[limit-1]
			out.NextCursor, err = EncodeCursor(scope, PagePosition{CreatedAt: last.CreatedAt, ID: last.Assistant.ID})
			if err != nil {
				return err
			}
			items = items[:limit]
		}
		for _, r := range items {
			if err := AuthorizeOwned(actor, ActionManage, r.Assistant.Resource); err != nil {
				return err
			}
			out.Items = append(out.Items, summaryView(r))
		}
		return nil
	})
	return out, err
}

func (s *AssistantService) Versions(ctx context.Context, actor domain.Actor, id string, request ports.PageRequest) (ports.Page[ports.AssistantVersionView], error) {
	out := ports.Page[ports.AssistantVersionView]{Items: []ports.AssistantVersionView{}}
	scope, limit, position, err := assistantPage(actor, "assistant:"+strings.ToLower(id)+":versions", request)
	if err != nil {
		return out, err
	}
	err = s.store.Transact(ctx, func(tx ports.AssistantTx) error {
		if _, err := ownedAssistant(ctx, tx, actor, id, false); err != nil {
			return err
		}
		items, err := tx.Versions(ctx, id, position, limit+1)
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
		out.Items = items
		return nil
	})
	return out, err
}
