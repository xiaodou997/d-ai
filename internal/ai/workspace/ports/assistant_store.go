package ports

import (
	"context"
	"encoding/json"
	"time"

	"xiaodou/dai/internal/ai/workspace/domain"
)

type PublishAssistant struct {
	AllowCopy  bool   `json:"allow_copy"`
	ChangeNote string `json:"change_note" maxLength:"500"`
}

type AssistantPreview struct {
	Instructions string `json:"instructions"`
	OutputMode   string `json:"output_mode"`
}

type AssistantVersionView struct {
	ID            string              `json:"id"`
	Number        int64               `json:"number"`
	DraftRevision int64               `json:"draft_revision"`
	Definition    AssistantDefinition `json:"definition"`
	ChangeNote    string              `json:"change_note"`
	CreatedAt     time.Time           `json:"created_at"`
}

type AssistantRecord struct {
	Assistant              domain.Assistant
	Draft                  AssistantDefinition
	DraftRevision          int64
	PublishedDraftRevision int64
	Version                domain.AssistantVersion
	Published              AssistantDefinition
	CreatedAt              time.Time
	CreatedBy              string
	UpdatedBy              string
}

type AssistantPosition struct {
	CreatedAt time.Time
	ID        string
}

type StoredMutation struct {
	Identity   MutationIdentity
	ResourceID string
	Result     json.RawMessage
}

// AssistantStore provides transaction ownership to the application. The
// adapter never decides a role's right to publish or view template contents.
type AssistantStore interface {
	Transact(context.Context, func(AssistantTx) error) error
}

type AssistantTx interface {
	AssistantSharingTx
	AssistantRuntimeTx
	// LockMutation serializes equal scope/key pairs even before a row exists.
	LockMutation(context.Context, MutationIdentity) (*StoredMutation, error)
	RecordMutation(context.Context, domain.Actor, StoredMutation) error
	Get(context.Context, string, bool) (AssistantRecord, error)
	ListOwned(context.Context, domain.Ownership, *AssistantPosition, int, bool) ([]AssistantRecord, error)
	Insert(context.Context, AssistantRecord) error
	Update(context.Context, AssistantRecord) error
	InsertVersion(context.Context, string, AssistantVersionView, string) error
	Versions(context.Context, string, *AssistantPosition, int) ([]AssistantVersionView, error)
}
