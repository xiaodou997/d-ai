// Package domain defines workspace content ownership independently of account
// administration. Managing an account never implies access to its content.
package domain

import (
	"strings"

	"xiaodou/dai/internal/ai/core/identity"
)

type Role int

const (
	RoleSuperAdmin    Role = 1
	RolePlatformAdmin Role = 2
	RoleTenant        Role = 3
	RoleCustomer      Role = 4
)

// Actor is built from a verified, current login identity, never a request body.
// Delegated operations sessions may administer accounts but not private content.
type Actor struct {
	UserID    string
	TenantID  string
	Role      Role
	Delegated bool
}

func (a Actor) Valid() bool {
	if !validID(a.UserID) || a.Delegated {
		return false
	}
	switch a.Role {
	case RoleSuperAdmin, RolePlatformAdmin:
		return a.TenantID == ""
	case RoleTenant, RoleCustomer:
		return validID(a.TenantID)
	default:
		return false
	}
}

func (a Actor) IsPlatform() bool {
	return a.Valid() && (a.Role == RoleSuperAdmin || a.Role == RolePlatformAdmin)
}

// Ownership names the content owner, not the last operator or creator.
type Ownership struct {
	Scope    identity.Scope
	TenantID string
	UserID   string
}

func (o Ownership) Valid() bool {
	switch o.Scope {
	case identity.ScopePlatform:
		return o.TenantID == "" && o.UserID == ""
	case identity.ScopeTenant:
		return validID(o.TenantID) && o.UserID == ""
	case identity.ScopeUser:
		return validID(o.TenantID) && validID(o.UserID)
	default:
		return false
	}
}

func (o Ownership) OwnedBy(a Actor) bool {
	if !o.Valid() || !a.Valid() {
		return false
	}
	switch o.Scope {
	case identity.ScopePlatform:
		return a.IsPlatform()
	case identity.ScopeTenant:
		return a.Role == RoleTenant && a.TenantID == o.TenantID
	case identity.ScopeUser:
		return a.Role == RoleCustomer && a.TenantID == o.TenantID && a.UserID == o.UserID
	default:
		return false
	}
}

func validID(s string) bool { return s != "" && strings.TrimSpace(s) == s }

type ResourceKind string

const (
	KindAssistant        ResourceKind = "assistant"
	KindAssistantVersion ResourceKind = "assistant_version"
	KindProject          ResourceKind = "project"
	KindThread           ResourceKind = "thread"
	KindTask             ResourceKind = "task"
	KindArtifact         ResourceKind = "artifact"
	KindFile             ResourceKind = "file"
	KindArtifactGrant    ResourceKind = "artifact_grant"
	KindDiagnosticGrant  ResourceKind = "diagnostic_grant"
)

type State string

const (
	StateActive   State = "active"
	StateDisabled State = "disabled"
	StateArchived State = "archived"
	StateDeleted  State = "deleted"
)

// Resource contains authorization facts loaded by a repository, not client
// claims. File adapters mark only ready, non-deleted files active.
type Resource struct {
	ID    string
	Kind  ResourceKind
	Owner Ownership
	State State
}

func (r Resource) Valid() bool {
	if !validID(r.ID) || !r.Owner.Valid() || !SupportsScope(r.Kind, r.Owner.Scope) {
		return false
	}
	switch r.State {
	case StateActive, StateDisabled, StateArchived, StateDeleted:
		return true
	default:
		return false
	}
}

func SupportsScope(kind ResourceKind, scope identity.Scope) bool {
	switch kind {
	case KindAssistant, KindAssistantVersion:
		return scope == identity.ScopePlatform || scope == identity.ScopeTenant || scope == identity.ScopeUser
	case KindProject, KindArtifactGrant:
		return scope == identity.ScopeUser
	case KindThread, KindTask, KindArtifact, KindFile, KindDiagnosticGrant:
		return scope == identity.ScopeTenant || scope == identity.ScopeUser
	default:
		return false
	}
}
