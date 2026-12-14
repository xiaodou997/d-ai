package domain

import "time"

type Audience string

const (
	AudiencePrivate         Audience = "private"
	AudienceTenant          Audience = "tenant"
	AudienceAllTenants      Audience = "all_tenants"
	AudienceSelectedTenants Audience = "selected_tenants"
)

type Assistant struct {
	Resource
	CurrentVersionID string
	Audience         Audience
	AllowCopy        bool
	Revision         int64
}

type AssistantVersion struct {
	ID          string
	AssistantID string
	Number      int64
	RevokedAt   *time.Time
}

// OfficialAccess is the current tenant setting plus the platform's explicit
// grant, resolved server-side. An absent setting never enables an assistant.
type OfficialAccess struct {
	AssistantID       string
	TenantID          string
	Granted           bool
	Enabled           bool
	AcceptedVersionID string
}

// Artifact grants apply to one immutable result, never an entire project.
type ArtifactGrant struct {
	ID              string
	ArtifactID      string
	OriginProjectID string
	TenantID        string
	GrantorUserID   string
	GranteeUserID   string
	CreatedAt       time.Time
	ExpiresAt       time.Time
	RevokedAt       *time.Time
}

// Attachment identifies one file explicitly included in the granted result.
// It must be loaded from that immutable artifact, not submitted by a viewer.
type Attachment struct {
	ArtifactID string
	FileID     string
}

type DiagnosticGrant struct {
	ID             string
	Owner          Ownership
	TargetKind     ResourceKind
	TargetID       string
	GranteeAdminID string
	Purpose        string
	CreatedAt      time.Time
	ExpiresAt      time.Time
	RevokedAt      *time.Time
}
