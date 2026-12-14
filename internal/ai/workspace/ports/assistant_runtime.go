package ports

import (
	"context"
	"time"

	"xiaodou/dai/internal/ai/workspace/domain"
)

// These contracts are internal. Instructions and trusted history must never
// be used as the public session/task response.
type RuntimeTemplate struct {
	AssistantID, VersionID, Name, ModelPreference, Instructions string
}
type RuntimeModel struct{ GroupID, ModelCode, Protocol string }
type RuntimeCatalog interface {
	Models(context.Context, domain.Actor) ([]RuntimeModel, error)
}
type RuntimeSession struct {
	ID, ModelCode, GroupID string
	Owner                  domain.Ownership
	AssistantBound         bool
	AssistantID, VersionID string
	Values                 map[string]string
}
type RuntimeContext struct {
	Session  RuntimeSession
	Template RuntimeTemplate
	Protocol string
}
type AssistantTurnInput struct {
	FileIDs             []string `json:"file_ids,omitempty"`
	ProjectID           string   `json:"project_id,omitempty"`
	Content             string   `json:"content,omitempty"`
	RegenerateMessageID string   `json:"regenerate_message_id,omitempty"`
}
type RuntimeMessage struct{ Role, Content string }
type AssistantRun struct {
	ProjectID          string    `json:"project_id,omitempty"`
	ID                 string    `json:"id"`
	SessionID          string    `json:"session_id"`
	TaskID             string    `json:"task_id"`
	RequestID          string    `json:"request_id"`
	AssistantID        string    `json:"assistant_id"`
	VersionID          string    `json:"assistant_version_id"`
	UserMessageID      string    `json:"user_message_id"`
	AssistantMessageID string    `json:"assistant_message_id"`
	Status             string    `json:"status"`
	Content            string    `json:"content"`
	ErrorCode          string    `json:"error_code,omitempty"`
	CallerChargeMicro  int64     `json:"caller_charge_micro"`
	CreatedAt          time.Time `json:"created_at"`
}
type PreparedAssistantTurn struct {
	Context  RuntimeContext
	Run      AssistantRun
	Messages []RuntimeMessage
}
type RunCompletion struct {
	Status, Content, ErrorCode string
	CallerChargeMicro          int64
}

type AssistantRuntime interface {
	ResolveNew(context.Context, domain.Actor, string, map[string]string) (RuntimeTemplate, error)
	ResolveSession(context.Context, domain.Actor, string) (RuntimeContext, error)
	BeginTurn(context.Context, domain.Actor, string, string, string, AssistantTurnInput) (PreparedAssistantTurn, error)
	CheckTurn(context.Context, domain.Actor, string, string, string) error
	Progress(context.Context, domain.Actor, string, string, string, string) error
	Finish(context.Context, domain.Actor, string, string, string, RunCompletion) error
	Run(context.Context, domain.Actor, string, string) (AssistantRun, error)
}

type AssistantRuntimeTx interface {
	RuntimeProject(context.Context, RuntimeSession, string) error
	RuntimeSession(context.Context, string, bool) (RuntimeSession, error)
	ExecutionTask(context.Context, domain.Actor, string, string, string) error
	BeginAssistantRun(context.Context, RuntimeSession, string, string, AssistantTurnInput) (AssistantRun, []RuntimeMessage, string, error)
	AssistantRun(context.Context, string, string) (AssistantRun, error)
	ProgressAssistantRun(context.Context, string, string, string) error
	FinishAssistantRun(context.Context, string, string, RunCompletion) error
}
