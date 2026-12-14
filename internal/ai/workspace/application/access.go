// Package application owns workspace authorization and use cases. All facts
// supplied to a policy come from verified identity and repository reads. Callers
// must re-read them for each request (and before queued upstream execution).
package application

import (
	"time"

	"xiaodou/dai/internal/ai/core/identity"
	errors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace/domain"
)

type Action string

const (
	ActionRead    Action = "read"
	ActionManage  Action = "manage"
	ActionRestore Action = "restore"
	ActionShare   Action = "share"
)

// CreationOwner never accepts tenant/user IDs from the command payload.
func CreationOwner(actor domain.Actor, kind domain.ResourceKind, scope identity.Scope) (domain.Ownership, error) {
	owner := domain.Ownership{Scope: scope}
	if scope != identity.ScopePlatform {
		owner.TenantID = actor.TenantID
	}
	if scope == identity.ScopeUser {
		owner.UserID = actor.UserID
	}
	if !domain.SupportsScope(kind, scope) || !owner.OwnedBy(actor) {
		return domain.Ownership{}, errors.ErrForbidden
	}
	return owner, nil
}

// AuthorizeOwned is shared by reads, edits, exports and deletes. A caller must
// pass this check before returning a resource or a conflict containing its data.
// Listing repositories must apply the same owner filter before pagination.
func AuthorizeOwned(actor domain.Actor, action Action, resource domain.Resource) error {
	if !actor.Valid() {
		return errors.ErrForbidden
	}
	if !resource.Valid() || !resource.Owner.OwnedBy(actor) {
		return errors.ErrNotFound
	}
	switch action {
	case ActionRead:
		if resource.State == domain.StateActive || resource.State == domain.StateArchived {
			return nil
		}
	case ActionManage:
		if resource.State != domain.StateDeleted {
			return nil
		}
	case ActionRestore:
		if resource.State == domain.StateDeleted {
			return nil
		}
	case ActionShare:
		if resource.Kind == domain.KindArtifact && resource.Owner.Scope == identity.ScopeUser && resource.State == domain.StateActive {
			return nil
		}
	default:
		return errors.ErrForbidden
	}
	return errors.ErrNotFound
}

// AuthorizeAssistantUse authorizes a *new* conversation at the effective
// version. Existing conversations require separate, server-verified version
// bindings in the runtime use case; callers cannot opt into a historical version.
func AuthorizeAssistantUse(actor domain.Actor, assistant domain.Assistant, version domain.AssistantVersion, official domain.OfficialAccess) error {
	if !actor.Valid() {
		return errors.ErrForbidden
	}
	if !assistant.Valid() || assistant.Kind != domain.KindAssistant || assistant.State != domain.StateActive ||
		version.ID == "" || version.AssistantID != assistant.ID || version.Number < 1 || version.RevokedAt != nil || actor.IsPlatform() {
		return errors.ErrNotFound
	}
	switch assistant.Owner.Scope {
	case identity.ScopeUser:
		if assistant.Audience == domain.AudiencePrivate && assistant.Owner.OwnedBy(actor) && version.ID == assistant.CurrentVersionID {
			return nil
		}
	case identity.ScopeTenant:
		if assistant.Audience == domain.AudienceTenant && actor.TenantID == assistant.Owner.TenantID && version.ID == assistant.CurrentVersionID {
			return nil
		}
	case identity.ScopePlatform:
		if official.AssistantID != assistant.ID || official.TenantID != actor.TenantID || !official.Enabled || official.AcceptedVersionID != version.ID {
			break
		}
		if assistant.Audience == domain.AudienceAllTenants || (assistant.Audience == domain.AudienceSelectedTenants && official.Granted) {
			return nil
		}
	}
	return errors.ErrNotFound
}

// Viewing/copying a shared definition requires the explicit copy license in
// addition to use access. Owners can edit drafts while a version is disabled.
func AuthorizeAssistantDefinition(actor domain.Actor, assistant domain.Assistant, version domain.AssistantVersion, official domain.OfficialAccess) error {
	if assistant.Kind != domain.KindAssistant || version.ID == "" || version.AssistantID != assistant.ID || version.Number < 1 {
		return errors.ErrNotFound
	}
	if err := AuthorizeOwned(actor, ActionManage, assistant.Resource); err == nil {
		return nil
	}
	if err := AuthorizeAssistantUse(actor, assistant, version, official); err != nil {
		return err
	}
	if !assistant.AllowCopy {
		return errors.ErrForbidden
	}
	return nil
}

// Continuation is only for an immutable version binding loaded from an owned
// session. It preserves earlier versions across upgrades while still checking
// current lifecycle, distribution, consent and explicit version revocation.
func AuthorizeAssistantContinuation(actor domain.Actor, assistant domain.Assistant, version domain.AssistantVersion, official domain.OfficialAccess) error {
	if assistant.Owner.Scope == identity.ScopePlatform {
		if official.AcceptedVersionID == "" {
			return errors.ErrNotFound
		}
		official.AcceptedVersionID = version.ID
	} else {
		assistant.CurrentVersionID = version.ID
	}
	return AuthorizeAssistantUse(actor, assistant, version, official)
}

func AuthorizeArtifactRead(actor domain.Actor, artifact domain.Resource, grant domain.ArtifactGrant, now time.Time) error {
	if !actor.Valid() {
		return errors.ErrForbidden
	}
	if artifact.Kind != domain.KindArtifact || !artifact.Valid() || artifact.State != domain.StateActive {
		return errors.ErrNotFound
	}
	if artifact.Owner.OwnedBy(actor) {
		return nil
	}
	if actor.Role != domain.RoleCustomer || artifact.Owner.Scope != identity.ScopeUser ||
		grant.ID == "" || grant.ArtifactID != artifact.ID || grant.TenantID != artifact.Owner.TenantID ||
		grant.TenantID != actor.TenantID || grant.GrantorUserID != artifact.Owner.UserID || grant.GranteeUserID != actor.UserID ||
		!activeGrant(grant.CreatedAt, grant.ExpiresAt, grant.RevokedAt, now) {
		return errors.ErrNotFound
	}
	return nil
}

func AuthorizeFileRead(actor domain.Actor, file, artifact domain.Resource, attachment domain.Attachment, grant domain.ArtifactGrant, now time.Time) error {
	if !actor.Valid() {
		return errors.ErrForbidden
	}
	if file.Kind != domain.KindFile || !file.Valid() || file.State != domain.StateActive {
		return errors.ErrNotFound
	}
	if file.Owner.OwnedBy(actor) {
		return nil
	}
	if attachment.FileID != file.ID || attachment.ArtifactID != artifact.ID || file.Owner != artifact.Owner {
		return errors.ErrNotFound
	}
	return AuthorizeArtifactRead(actor, artifact, grant, now)
}

// This check is required at both debug capture and body-read boundaries.
// A diagnostic grant never permits ordinary edits or provenance traversal.
func AuthorizeDiagnostic(actor domain.Actor, target domain.Resource, grant domain.DiagnosticGrant, now time.Time) error {
	if !actor.Valid() {
		return errors.ErrForbidden
	}
	if !actor.IsPlatform() || !target.Valid() || target.Owner.Scope == identity.ScopePlatform || target.State == domain.StateDeleted ||
		grant.ID == "" || grant.Owner != target.Owner || grant.TargetKind != target.Kind || grant.TargetID != target.ID ||
		grant.GranteeAdminID != actor.UserID || grant.Purpose == "" ||
		!activeGrant(grant.CreatedAt, grant.ExpiresAt, grant.RevokedAt, now) || grant.ExpiresAt.Sub(grant.CreatedAt) > time.Hour {
		return errors.ErrNotFound
	}
	return nil
}

func activeGrant(created, expires time.Time, revoked *time.Time, now time.Time) bool {
	return !now.IsZero() && !created.IsZero() && !created.After(now) && expires.After(created) && now.Before(expires) && revoked == nil
}
