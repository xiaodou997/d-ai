package application

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"xiaodou/dai/internal/ai/core/identity"
	aierrors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

type RuntimeService struct {
	store   ports.AssistantStore
	catalog ports.RuntimeCatalog
}

func NewRuntimeService(store ports.AssistantStore, catalog ports.RuntimeCatalog) *RuntimeService {
	return &RuntimeService{store: store, catalog: catalog}
}

var _ ports.AssistantRuntime = (*RuntimeService)(nil)

func runtimeActor(a domain.Actor) bool {
	return a.Valid() && (a.Role == domain.RoleTenant || a.Role == domain.RoleCustomer)
}

func runtimeTemplate(ctx context.Context, tx ports.AssistantTx, actor domain.Actor, id, versionID string, values map[string]string, bound bool) (ports.RuntimeTemplate, error) {
	if !runtimeActor(actor) {
		return ports.RuntimeTemplate{}, aierrors.ErrForbidden
	}
	if _, err := uuid.Parse(id); err != nil {
		return ports.RuntimeTemplate{}, aierrors.ErrNotFound
	}
	r, err := tx.Get(ctx, id, false)
	if err != nil {
		return ports.RuntimeTemplate{}, err
	}
	v, definition := r.Version, r.Published
	var access domain.OfficialAccess
	if r.Assistant.Owner.Scope == identity.ScopePlatform {
		setting, granted, err := tx.OfficialAccess(ctx, r.Assistant.ID, actor.TenantID)
		if err != nil {
			return ports.RuntimeTemplate{}, err
		}
		access = officialAccess(setting, granted)
		if !bound {
			versionID = setting.AcceptedVersionID
		}
	}
	if bound || r.Assistant.Owner.Scope == identity.ScopePlatform {
		if versionID == "" {
			return ports.RuntimeTemplate{}, aierrors.ErrNotFound
		}
		v, definition, err = tx.Version(ctx, r.Assistant.ID, versionID)
		if err != nil {
			return ports.RuntimeTemplate{}, err
		}
	}
	if bound {
		// The caller obtained this version from an immutable owned session, not
		// a version selector in an HTTP body. Updates only affect new sessions.
		err = AuthorizeAssistantContinuation(actor, r.Assistant, v, access)
	} else {
		err = AuthorizeAssistantUse(actor, r.Assistant, v, access)
	}
	if err != nil {
		return ports.RuntimeTemplate{}, err
	}
	preview, err := RenderAssistantPreview(definition, values)
	if err != nil {
		return ports.RuntimeTemplate{}, err
	}
	return ports.RuntimeTemplate{AssistantID: r.Assistant.ID, VersionID: v.ID, Name: definition.Name, ModelPreference: definition.ModelPreference, Instructions: preview.Instructions}, nil
}
func (s *RuntimeService) ResolveNew(ctx context.Context, actor domain.Actor, id string, values map[string]string) (ports.RuntimeTemplate, error) {
	var out ports.RuntimeTemplate
	err := s.store.Transact(ctx, func(tx ports.AssistantTx) error {
		var err error
		out, err = runtimeTemplate(ctx, tx, actor, id, "", values, false)
		return err
	})
	return out, err
}
func ownedRuntimeSession(ctx context.Context, tx ports.AssistantTx, a domain.Actor, id string, lock bool) (ports.RuntimeSession, error) {
	if !runtimeActor(a) {
		return ports.RuntimeSession{}, aierrors.ErrForbidden
	}
	if _, err := uuid.Parse(id); err != nil {
		return ports.RuntimeSession{}, aierrors.ErrNotFound
	}
	r, err := tx.RuntimeSession(ctx, id, lock)
	if err != nil {
		return r, err
	}
	if !r.Owner.OwnedBy(a) || !r.AssistantBound {
		return ports.RuntimeSession{}, aierrors.ErrNotFound
	}
	return r, nil
}
func (s *RuntimeService) resolve(ctx context.Context, tx ports.AssistantTx, a domain.Actor, id string, lock bool) (ports.RuntimeContext, error) {
	r, err := ownedRuntimeSession(ctx, tx, a, id, lock)
	if err != nil {
		return ports.RuntimeContext{}, err
	}
	t, err := runtimeTemplate(ctx, tx, a, r.AssistantID, r.VersionID, r.Values, true)
	if err != nil {
		return ports.RuntimeContext{}, err
	}
	return ports.RuntimeContext{Session: r, Template: t}, nil
}
func (s *RuntimeService) resolveModel(ctx context.Context, a domain.Actor, r ports.RuntimeContext) (ports.RuntimeContext, error) {
	if s.catalog == nil {
		return r, aierrors.ErrForbidden
	}
	models, err := s.catalog.Models(ctx, a)
	if err != nil {
		return r, err
	}
	for _, m := range models {
		if m.GroupID == r.Session.GroupID && m.ModelCode == r.Session.ModelCode && m.Protocol != "" {
			r.Protocol = m.Protocol
			return r, nil
		}
	}
	return r, aierrors.ErrForbidden
}
func (s *RuntimeService) ResolveSession(ctx context.Context, a domain.Actor, id string) (ports.RuntimeContext, error) {
	var out ports.RuntimeContext
	err := s.store.Transact(ctx, func(tx ports.AssistantTx) error {
		var err error
		out, err = s.resolve(ctx, tx, a, id, false)
		return err
	})
	if err != nil {
		return out, err
	}
	return s.resolveModel(ctx, a, out)
}
func ValidateAssistantTurn(in ports.AssistantTurnInput) error {
	if len(in.FileIDs) > 4 {
		return aierrors.NewValidationError("file_ids", "at most four text files are allowed")
	}
	seen := make(map[string]bool, len(in.FileIDs))
	for _, raw := range in.FileIDs {
		id, err := uuid.Parse(raw)
		if err != nil || seen[id.String()] {
			return aierrors.NewValidationError("file_ids", "distinct file IDs are required")
		}
		seen[id.String()] = true
	}

	if in.ProjectID != "" {
		if _, err := uuid.Parse(in.ProjectID); err != nil {
			return aierrors.NewValidationError("project_id", "invalid project")
		}
	}

	if in.RegenerateMessageID != "" {
		if _, err := uuid.Parse(in.RegenerateMessageID); err != nil || in.Content != "" || len(in.FileIDs) > 0 {
			return aierrors.NewValidationError("regenerate_message_id", "choose either new content or a previous reply")
		}
		return nil
	}
	if !utf8.ValidString(in.Content) || strings.TrimSpace(in.Content) == "" || utf8.RuneCountInString(in.Content) > 12000 {
		return aierrors.NewValidationError("content", "1 to 12000 characters are required")
	}
	return nil
}
func (s *RuntimeService) BeginTurn(ctx context.Context, a domain.Actor, id, taskID, requestID string, in ports.AssistantTurnInput) (ports.PreparedAssistantTurn, error) {
	var out ports.PreparedAssistantTurn
	if err := ValidateAssistantTurn(in); err != nil {
		return out, err
	}
	pre, err := s.ResolveSession(ctx, a, id)
	if err != nil {
		return out, err
	}
	err = s.store.Transact(ctx, func(tx ports.AssistantTx) error {
		resolved, err := s.resolve(ctx, tx, a, id, true)
		if err != nil {
			return err
		}
		if err := tx.ExecutionTask(ctx, a, taskID, requestID, resolved.Session.ID); err != nil {
			return err
		}
		if err := tx.RuntimeProject(ctx, resolved.Session, in.ProjectID); err != nil {
			return err
		}
		run, history, userText, err := tx.BeginAssistantRun(ctx, resolved.Session, taskID, requestID, in)
		if err != nil {
			return err
		}
		// Keep the most recent complete pairs; never accept client history or
		// create a dangling assistant-only history after trimming.
		start, total := len(history), 0
		for start >= 2 {
			n := utf8.RuneCountInString(history[start-2].Content) + utf8.RuneCountInString(history[start-1].Content)
			if total+n > 64000 {
				break
			}
			total += n
			start -= 2
		}
		messages := []ports.RuntimeMessage{{Role: "system", Content: resolved.Template.Instructions}}
		messages = append(messages, history[start:]...)
		messages = append(messages, ports.RuntimeMessage{Role: "user", Content: userText})
		resolved.Protocol = pre.Protocol
		out = ports.PreparedAssistantTurn{Context: resolved, Run: run, Messages: messages}
		return nil
	})
	return out, err
}
func (s *RuntimeService) CheckTurn(ctx context.Context, a domain.Actor, id, taskID, requestID string) error {
	if _, err := s.ResolveSession(ctx, a, id); err != nil {
		return err
	}
	return s.store.Transact(ctx, func(tx ports.AssistantTx) error {
		resolved, err := s.resolve(ctx, tx, a, id, false)
		if err != nil {
			return err
		}
		if err := tx.ExecutionTask(ctx, a, taskID, requestID, resolved.Session.ID); err != nil {
			return err
		}
		r, err := tx.AssistantRun(ctx, resolved.Session.ID, taskID)
		if err != nil {
			return err
		}
		if r.RequestID != requestID || r.Status != "running" {
			return aierrors.ErrConflict
		}
		return tx.RuntimeProject(ctx, resolved.Session, r.ProjectID)
	})
}
func (s *RuntimeService) Progress(ctx context.Context, a domain.Actor, id, taskID, requestID, content string) error {
	return s.store.Transact(ctx, func(tx ports.AssistantTx) error {
		r, err := ownedRuntimeSession(ctx, tx, a, id, false)
		if err != nil {
			return err
		}
		if err := tx.ExecutionTask(ctx, a, taskID, requestID, r.ID); err != nil {
			return err
		}
		return tx.ProgressAssistantRun(ctx, taskID, requestID, content)
	})
}
func (s *RuntimeService) Finish(ctx context.Context, a domain.Actor, id, taskID, requestID string, result ports.RunCompletion) error {
	switch result.Status {
	case "completed", "failed", "cancelled", "interrupted":
	default:
		return aierrors.ErrConflict
	}
	return s.store.Transact(ctx, func(tx ports.AssistantTx) error {
		session, err := ownedRuntimeSession(ctx, tx, a, id, false)
		if err != nil {
			return err
		}
		run, err := tx.AssistantRun(ctx, session.ID, taskID)
		if err != nil {
			return err
		}
		if run.RequestID != requestID {
			return aierrors.ErrNotFound
		}
		return tx.FinishAssistantRun(ctx, taskID, requestID, result)
	})
}
func (s *RuntimeService) Run(ctx context.Context, a domain.Actor, id, taskID string) (ports.AssistantRun, error) {
	var out ports.AssistantRun
	err := s.store.Transact(ctx, func(tx ports.AssistantTx) error {
		r, err := ownedRuntimeSession(ctx, tx, a, id, false)
		if err != nil {
			return err
		}
		out, err = tx.AssistantRun(ctx, r.ID, taskID)
		return err
	})
	return out, err
}
