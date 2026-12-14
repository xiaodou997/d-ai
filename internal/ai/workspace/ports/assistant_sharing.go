package ports

import (
	"context"
	"time"

	"xiaodou/dai/internal/ai/workspace/domain"
)

type DistributionInput struct {
	Audience  domain.Audience `json:"audience" enum:"all_tenants,selected_tenants"`
	TenantIDs []string        `json:"tenant_ids" maxItems:"1000"`
}
type AssistantDistribution struct {
	AssistantID string `json:"assistant_id"`
	Revision    int64  `json:"revision"`
	DistributionInput
}
type OfficialSettingsInput struct {
	Enabled           bool   `json:"enabled"`
	AcceptedVersionID string `json:"accepted_version_id,omitempty"`
}
type OfficialSetting struct {
	AssistantID       string
	TenantID          string
	Revision          int64
	Enabled           bool
	AcceptedVersionID string
}
type OfficialAssistant struct {
	ID                     string       `json:"id"`
	Name                   string       `json:"name"`
	Description            string       `json:"description"`
	State                  domain.State `json:"state"`
	LatestVersionID        string       `json:"latest_version_id"`
	LatestVersionRevoked   bool         `json:"latest_version_revoked"`
	AcceptedVersionID      string       `json:"accepted_version_id"`
	AcceptedVersionRevoked bool         `json:"accepted_version_revoked"`
	Enabled                bool         `json:"enabled"`
	Revision               int64        `json:"revision"`
	UpdateAvailable        bool         `json:"update_available"`
	Usable                 bool         `json:"usable"`
}
type OfficialRecord struct {
	Record   AssistantRecord
	Setting  OfficialSetting
	Granted  bool
	Accepted domain.AssistantVersion
}
type CatalogAssistant struct {
	ID            string       `json:"id"`
	Name          string       `json:"name"`
	Description   string       `json:"description"`
	Source        string       `json:"source" enum:"platform,tenant,user"`
	VersionID     string       `json:"version_id"`
	VersionNumber int64        `json:"version_number"`
	Inputs        []InputField `json:"inputs"`
	ExampleInput  string       `json:"example_input"`
	OutputMode    string       `json:"output_mode"`
	CanCopy       bool         `json:"can_copy"`
}
type CatalogRecord struct {
	Assistant  domain.Assistant
	Version    domain.AssistantVersion
	Definition AssistantDefinition
	Access     domain.OfficialAccess
	CreatedAt  time.Time
}

type SubmissionState string

const (
	SubmissionPending   SubmissionState = "pending"
	SubmissionApproved  SubmissionState = "approved"
	SubmissionRejected  SubmissionState = "rejected"
	SubmissionWithdrawn SubmissionState = "withdrawn"
)

type SubmissionView struct {
	ID                   string              `json:"id"`
	SubmitterID          string              `json:"submitter_id"`
	Definition           AssistantDefinition `json:"definition"`
	State                SubmissionState     `json:"state"`
	Revision             int64               `json:"revision"`
	ReviewNote           string              `json:"review_note"`
	ResultingAssistantID string              `json:"resulting_assistant_id,omitempty"`
	CreatedAt            time.Time           `json:"created_at"`
}
type SubmissionRecord struct {
	SubmissionView
	TenantID          string
	SourceAssistantID string
	SourceRevision    int64
	ReviewerID        string
}
type SubmissionQuery struct {
	PageRequest
	State SubmissionState
}
type ReviewInput struct {
	Note      string `json:"note" maxLength:"500"`
	AllowCopy bool   `json:"allow_copy"`
}

type AssistantSharing interface {
	Distribution(context.Context, domain.Actor, string) (AssistantDistribution, error)
	SetDistribution(context.Context, domain.Actor, string, DistributionInput, Mutation) (AssistantDistribution, error)
	OfficialAssistants(context.Context, domain.Actor, PageRequest) (Page[OfficialAssistant], error)
	SetOfficialSettings(context.Context, domain.Actor, string, OfficialSettingsInput, Mutation) (OfficialAssistant, error)
	RevokeVersion(context.Context, domain.Actor, string, string, Mutation) (AssistantDistribution, error)
	Catalog(context.Context, domain.Actor, PageRequest) (Page[CatalogAssistant], error)
	Submit(context.Context, domain.Actor, string, Mutation) (SubmissionView, error)
	Submissions(context.Context, domain.Actor, SubmissionQuery) (Page[SubmissionView], error)
	Submission(context.Context, domain.Actor, string) (SubmissionView, error)
	Withdraw(context.Context, domain.Actor, string, Mutation) (SubmissionView, error)
	Review(context.Context, domain.Actor, string, bool, ReviewInput, Mutation) (SubmissionView, error)
}

type AssistantSharingTx interface {
	DistributionTenants(context.Context, string) ([]string, error)
	ReplaceDistribution(context.Context, string, DistributionInput) error
	OfficialAccess(context.Context, string, string) (OfficialSetting, bool, error)
	SaveOfficialSetting(context.Context, OfficialSetting) error
	ListOfficial(context.Context, string, *AssistantPosition, int) ([]OfficialRecord, error)
	Version(context.Context, string, string) (domain.AssistantVersion, AssistantDefinition, error)
	RevokeVersion(context.Context, string, string) error
	ListCatalog(context.Context, domain.Actor, *AssistantPosition, int) ([]CatalogRecord, error)
	InsertSubmission(context.Context, SubmissionRecord) error
	GetSubmission(context.Context, string, bool) (SubmissionRecord, error)
	UpdateSubmission(context.Context, SubmissionRecord) error
	ListSubmissions(context.Context, domain.Actor, SubmissionState, *AssistantPosition, int) ([]SubmissionRecord, error)
}
