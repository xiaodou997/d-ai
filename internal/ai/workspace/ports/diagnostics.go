package ports

import (
	"context"
	"encoding/json"
	"time"
	"xiaodou/dai/internal/ai/workspace/domain"
)

type DiagnosticConsent struct {
	TargetKind string `json:"target_kind" enum:"thread,task,file,artifact"`
	TargetID   string `json:"target_id" format:"uuid"`
	AdminID    string `json:"admin_id" minLength:"1" maxLength:"128"`
	Purpose    string `json:"purpose" minLength:"1" maxLength:"240"`
	Minutes    int    `json:"minutes,omitempty" minimum:"1" maximum:"60" default:"30"`
}
type DiagnosticGrantView struct {
	ID string `json:"id"`
	DiagnosticConsent
	Revision  int64      `json:"revision"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
	Active    bool       `json:"active"`
}
type ContentAccessEvent struct {
	ID        string    `json:"id"`
	GrantID   string    `json:"grant_id"`
	ActorID   string    `json:"actor_id"`
	Action    string    `json:"action"`
	Outcome   string    `json:"outcome"`
	CreatedAt time.Time `json:"created_at"`
}
type DiagnosticContent struct {
	GrantID   string            `json:"grant_id"`
	Kind      string            `json:"kind"`
	Content   json.RawMessage   `json:"content,omitempty"`
	File      *SharedAttachment `json:"file,omitempty"`
	ExpiresAt time.Time         `json:"expires_at"`
}
type DiagnosticRecord struct {
	Grant domain.DiagnosticGrant
	View  DiagnosticGrantView
}
type DiagnosticRead struct {
	Record  DiagnosticRecord
	Content json.RawMessage
	File    *AssetRecord
}
type DiagnosticLibrary interface {
	Create(context.Context, domain.Actor, DiagnosticConsent, Mutation) (DiagnosticGrantView, error)
	Grants(context.Context, domain.Actor, PageRequest) (Page[DiagnosticGrantView], error)
	Revoke(context.Context, domain.Actor, string, Mutation) (DiagnosticGrantView, error)
	Events(context.Context, domain.Actor, PageRequest) (Page[ContentAccessEvent], error)
	Content(context.Context, domain.Actor, string) (DiagnosticContent, error)
	ReadFile(context.Context, domain.Actor, string, string, string) (FileContent, error)
	RequestPayload(context.Context, domain.Actor, string, string) (json.RawMessage, error)
}
type DiagnosticStore interface {
	Create(context.Context, domain.Actor, DiagnosticConsent, MutationIdentity) (DiagnosticGrantView, error)
	Grants(context.Context, domain.Actor, PageRequest) (Page[DiagnosticGrantView], error)
	Revoke(context.Context, domain.Actor, string, Mutation, MutationIdentity) (DiagnosticGrantView, error)
	Events(context.Context, domain.Actor, PageRequest) (Page[ContentAccessEvent], error)
	Read(context.Context, domain.Actor, string, string, string) (DiagnosticRead, error)
	ConfirmRead(context.Context, domain.Actor, string, string) error
}

// Capture is wired only to the trusted request recorder, never HTTP payloads.
// Grant IDs are sampled before upstream execution and rechecked at persistence.
type DiagnosticCapture interface {
	CaptureGrants(context.Context, string) ([]string, error)
	Capture(context.Context, string, []string, []byte) error
}
