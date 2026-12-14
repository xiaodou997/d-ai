package ports

import (
	"context"
	"time"

	"xiaodou/dai/internal/ai/workspace/domain"
)

type FileView struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	ContentType string     `json:"content_type"`
	Bytes       int64      `json:"bytes"`
	Checksum    string     `json:"checksum"`
	State       string     `json:"state"`
	Width       int        `json:"width,omitempty"`
	Height      int        `json:"height,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
}
type ArtifactView struct {
	ID          string    `json:"id"`
	Kind        string    `json:"kind"`
	File        FileView  `json:"file"`
	SourceKind  string    `json:"source_kind"`
	SourceID    string    `json:"source_id"`
	OutputIndex int       `json:"output_index"`
	CreatedAt   time.Time `json:"created_at"`
}
type AssetRecord struct {
	FileView
	Owner    domain.Ownership
	Lease    string
	Attempts int
}
type AssetReservation struct {
	Name, ContentType, Checksum, Scope, Key, Fingerprint string
	Bytes                                                int64
	Source                                               *SaveArtifact
	ExpiresAt                                            *time.Time
}

// SourceSnapshot is trusted repository data, never a caller-supplied URL/path.
type SourceSnapshot struct {
	Variant                         string
	Kind, Text, TaskID              string
	OutputIndex                     int
	Ref, URL, Base64, InlineVersion string
	ExpiresAt                       *time.Time
}
type TaskImageRef struct {
	TaskID  string `json:"task_id"`
	Index   int    `json:"index"`
	Variant string `json:"variant,omitempty"`
}

const MaxPreviewChecks = 32

type AssetStore interface {
	TaskImageSources(context.Context, domain.Actor, []TaskImageRef, bool) (map[TaskImageRef]SourceSnapshot, error)
	FindReservation(context.Context, domain.Actor, string, string, string) (AssetRecord, error)
	Reserve(context.Context, domain.Actor, AssetReservation) (AssetRecord, error)
	File(context.Context, domain.Actor, string) (AssetRecord, error)
	Files(context.Context, domain.Actor, PageRequest) (Page[FileView], error)
	Artifact(context.Context, domain.Actor, string) (ArtifactView, error)
	ArtifactForFile(context.Context, domain.Actor, string) (ArtifactView, error)
	Artifacts(context.Context, domain.Actor, PageRequest) (Page[ArtifactView], error)
	DeleteFile(context.Context, domain.Actor, string) error
	DeleteArtifact(context.Context, domain.Actor, string) error
	Source(context.Context, domain.Actor, SaveArtifact) (SourceSnapshot, error)
	Uploaded(context.Context, string) error
	Claim(context.Context) (AssetRecord, error)
	Complete(context.Context, AssetRecord, int, int) error
	Retry(context.Context, AssetRecord) error
	Purge(context.Context) error
	Garbage(context.Context) (string, string, error)
	ForgetGarbage(context.Context, string, string) error
	PrivateEphemeral(context.Context, string) (bool, error)
}
type AssetBlobs interface {
	Put(context.Context, string, string, []byte) error
	Read(context.Context, string, string, int64) ([]byte, error)
	Preview(context.Context, string, []byte) (int, int, error)
	Remove(context.Context, string) error
	SweepTemps(context.Context) error
}
type AssetSourceMedia interface {
	Load(context.Context, SourceSnapshot, bool) (FileContent, error)
}
type FileContent struct {
	Version           string
	Name, ContentType string
	Data              []byte
}
type AssetLibrary interface {
	PreviewVersions(context.Context, domain.Actor, []TaskImageRef) ([]string, error)
	TaskImage(context.Context, domain.Actor, string, int, string) (FileContent, error)
	PrivateEphemeral(context.Context, string) (bool, error)
	Upload(context.Context, domain.Actor, string, string, []byte, Mutation) (FileView, error)
	Save(context.Context, domain.Actor, SaveArtifact, Mutation) (ArtifactView, error)
	File(context.Context, domain.Actor, string) (FileView, error)
	Files(context.Context, domain.Actor, PageRequest) (Page[FileView], error)
	Artifact(context.Context, domain.Actor, string) (ArtifactView, error)
	Artifacts(context.Context, domain.Actor, PageRequest) (Page[ArtifactView], error)
	Read(context.Context, domain.Actor, string, string) (FileContent, error)
	ReadText(context.Context, domain.Actor, string, int) (string, error)
	DeleteFile(context.Context, domain.Actor, string) error
	DeleteArtifact(context.Context, domain.Actor, string) error
}
