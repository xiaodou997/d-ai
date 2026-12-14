package ports

import (
	"context"
	"time"
	"xiaodou/dai/internal/ai/workspace/domain"
)

// Document is an opaque, versioned editor project. Only validated projects enter
// storage; the scene, rather than its generation plan, is authoritative.
type PresentationWrite struct {
	Document string `json:"document" maxLength:"8388608" doc:"Serialized dai.presentation v1 or v2 project"`
}
type PresentationSummary struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Revision  int64     `json:"revision"`
	Pages     int       `json:"pages"`
	StyleID   string    `json:"style_id"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
type Presentation struct {
	PresentationSummary
	Document string `json:"document"`
}
type PresentationCommand struct {
	ID, Title, StyleID, Document string
	Pages                        int
	ExpectedRevision             int64
}
type PresentationLibrary interface {
	Presentations(context.Context, domain.Actor, PageRequest) (Page[PresentationSummary], error)
	Presentation(context.Context, domain.Actor, string, int64) (Presentation, error)
	SavePresentation(context.Context, domain.Actor, string, PresentationWrite, Mutation) (PresentationSummary, error)
	PresentationVersions(context.Context, domain.Actor, string) ([]PresentationSummary, error)
}
type PresentationStore interface {
	Presentations(context.Context, domain.Actor, PageRequest) (Page[PresentationSummary], error)
	Presentation(context.Context, domain.Actor, string, int64) (Presentation, error)
	SavePresentation(context.Context, domain.Actor, PresentationCommand, MutationIdentity) (PresentationSummary, error)
	PresentationVersions(context.Context, domain.Actor, string) ([]PresentationSummary, error)
}
