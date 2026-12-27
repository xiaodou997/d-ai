package ports

import (
	"context"
	"time"
	"xiaodou/dai/internal/ai/workspace/domain"
)

type ProjectReference struct {
	Kind       string `json:"kind" enum:"thread,artifact,file"`
	ResourceID string `json:"resource_id" format:"uuid"`
}
type ProjectItem struct {
	AssistantBound bool   `json:"assistant_bound" doc:"对话是否绑定助手，其他资源为 false"`
	ID             string `json:"id"`
	ProjectReference
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"created_at"`
}
type ArtifactGrantView struct {
	ID              string     `json:"id"`
	ArtifactID      string     `json:"artifact_id"`
	ProjectID       string     `json:"project_id,omitempty"`
	RecipientUserID string     `json:"recipient_user_id"`
	Revision        int64      `json:"revision"`
	CreatedAt       time.Time  `json:"created_at"`
	ExpiresAt       time.Time  `json:"expires_at"`
	RevokedAt       *time.Time `json:"revoked_at,omitempty"`
}
type SharePreview struct {
	RecipientUserID string         `json:"recipient_user_id"`
	Artifact        SharedArtifact `json:"artifact"`
	Notice          string         `json:"notice"`
}
type TrashItem struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind" enum:"project,artifact,file"`
	Title     string    `json:"title"`
	Revision  int64     `json:"revision"`
	DeletedAt time.Time `json:"deleted_at"`
	PurgeAt   time.Time `json:"purge_at"`
}
type RequestProjectOrigin struct {
	RequestID    string    `json:"request_id"`
	RunID        string    `json:"run_id"`
	SessionID    string    `json:"session_id"`
	ProjectID    string    `json:"project_id"`
	ProjectTitle string    `json:"project_title,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

type ProjectLibrary interface {
	Projects(context.Context, domain.Actor, string, PageRequest) (Page[ProjectSummary], error)
	Project(context.Context, domain.Actor, string) (ProjectSummary, error)
	CreateProject(context.Context, domain.Actor, CreateProject, Mutation) (ProjectSummary, error)
	RenameProject(context.Context, domain.Actor, string, CreateProject, Mutation) (ProjectSummary, error)
	SetProjectState(context.Context, domain.Actor, string, string, Mutation) (ProjectSummary, error)
	ProjectItems(context.Context, domain.Actor, string, PageRequest) (Page[ProjectItem], error)
	LinkProject(context.Context, domain.Actor, string, ProjectReference, bool, Mutation) (ProjectSummary, error)
	PreviewShare(context.Context, domain.Actor, ShareArtifact) (SharePreview, error)
	Share(context.Context, domain.Actor, ShareArtifact, Mutation) (ArtifactGrantView, error)
	Grants(context.Context, domain.Actor, PageRequest) (Page[ArtifactGrantView], error)
	RevokeShare(context.Context, domain.Actor, string, Mutation) (ArtifactGrantView, error)
	Shared(context.Context, domain.Actor, PageRequest) (Page[SharedArtifact], error)
	SharedArtifact(context.Context, domain.Actor, string) (SharedArtifact, error)
	ReadShared(context.Context, domain.Actor, string, string, string) (FileContent, error)
	Trash(context.Context, domain.Actor, PageRequest) (Page[TrashItem], error)
	Restore(context.Context, domain.Actor, string, string, Mutation) error
	RequestOrigin(context.Context, domain.Actor, string) (RequestProjectOrigin, error)
}

// Internal validated command. Mutation and result commit atomically in storage.
type ContentCommand struct {
	Operation, ID, Title, State, Kind string
	Reference                         ProjectReference
	Share                             ShareArtifact
	ExpectedRevision                  int64
}
type ContentResult struct {
	Project *ProjectSummary    `json:"project,omitempty"`
	Grant   *ArtifactGrantView `json:"grant,omitempty"`
}

// ShareRecord contains trusted authorization facts, never returned over HTTP.
type ShareRecord struct {
	Grant domain.ArtifactGrant
	File  AssetRecord
	Kind  string
}
type ProjectStore interface {
	Apply(context.Context, domain.Actor, ContentCommand, MutationIdentity) (ContentResult, error)
	Projects(context.Context, domain.Actor, string, PageRequest) (Page[ProjectSummary], error)
	Project(context.Context, domain.Actor, string) (ProjectSummary, error)
	ProjectItems(context.Context, domain.Actor, string, PageRequest) (Page[ProjectItem], error)
	PreviewShare(context.Context, domain.Actor, ShareArtifact) (ShareRecord, error)
	Grants(context.Context, domain.Actor, PageRequest) (Page[ArtifactGrantView], error)
	Shared(context.Context, domain.Actor, PageRequest) (Page[SharedArtifact], error)
	SharedRecord(context.Context, domain.Actor, string) (ShareRecord, error)
	Trash(context.Context, domain.Actor, PageRequest) (Page[TrashItem], error)
	RequestOrigin(context.Context, domain.Actor, string) (RequestProjectOrigin, error)
}
