package console

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"go.uber.org/zap"
	"xiaodou/dai/internal/ai/asynctask"
	"xiaodou/dai/internal/ai/core/identity"
	coreruntime "xiaodou/dai/internal/ai/core/runtime"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/gateway"
	"xiaodou/dai/internal/ai/serving"
	workspaceapp "xiaodou/dai/internal/ai/workspace/application"
	workspacedomain "xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

const assistantChatTaskType = "console.assistant.chat"

type assistantTaskAdmission interface {
	Admit(context.Context, serving.AdmissionInput) error
}
type assistantTaskSubmission struct {
	SessionID string `json:"session_id"`
	ports.AssistantTurnInput
}
type assistantTaskInput struct {
	assistantTaskSubmission
	AssistantID string `json:"assistant_id"`
	VersionID   string `json:"assistant_version_id"`
}
type assistantTaskHandler struct {
	assets    ports.AssetLibrary
	runtime   ports.AssistantRuntime
	replayer  consoleImageReplayer
	subjects  asynctask.SubjectResolver
	admission assistantTaskAdmission
	logger    *zap.Logger
}

func (s *Console) RegisterAssistantTaskHandler(engine *asynctask.Engine) {
	if engine == nil || s.assistantRuntime == nil || s.taskSubjects == nil || s.taskAdmission == nil {
		panic("console: assistant task dependencies are required")
	}
	if s.asyncTasks != nil && s.asyncTasks != engine {
		panic("console: inconsistent task engine")
	}
	s.asyncTasks = engine
	engine.Register(assistantChatTaskType, &assistantTaskHandler{assets: s.assetLibrary, runtime: s.assistantRuntime, replayer: s.gateway, subjects: s.taskSubjects, admission: s.taskAdmission, logger: s.logger}, asynctask.Options{MaxAttempts: 1, OwnerOnly: true, TTL: s.asyncTaskConfig.Retention})
}
func assistantActor(subject identity.Subject) (workspacedomain.Actor, error) {
	a := workspacedomain.Actor{UserID: subject.JWTAuthUserID, TenantID: subject.TenantID, Role: workspacedomain.Role(subject.JWTAuthUserType)}
	if subject.AuthMethod != identity.AuthMethodJWT || subject.JWTSessionID == "" || !a.Valid() {
		return a, domain.ErrForbidden
	}
	if a.Role == workspacedomain.RoleCustomer && subject.Scope == identity.ScopeUser && subject.UserID == a.UserID {
		return a, nil
	}
	if a.Role == workspacedomain.RoleTenant && subject.Scope == identity.ScopeTenant && subject.UserID == "" {
		return a, nil
	}
	return a, domain.ErrForbidden
}
func strictAssistantJSON(raw []byte, out any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil {
		return domain.NewValidationError("body", "invalid assistant request")
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return domain.NewValidationError("body", "one JSON object is required")
	}
	return nil
}
func (h *assistantTaskHandler) Prepare(ctx context.Context, sub asynctask.Submission) (asynctask.Prepared, error) {
	actor, err := assistantActor(sub.Subject)
	if err != nil {
		return asynctask.Prepared{}, assistantTaskError(err)
	}
	media, _, err := mime.ParseMediaType(sub.ContentType)
	if err != nil || media != "application/json" {
		return asynctask.Prepared{}, asynctask.Errorf(400, "invalid_body", "application/json is required")
	}
	var input assistantTaskSubmission
	if err := strictAssistantJSON(sub.Body, &input); err != nil {
		return asynctask.Prepared{}, assistantTaskError(err)
	}
	if err := workspaceapp.ValidateAssistantTurn(input.AssistantTurnInput); err != nil {
		return asynctask.Prepared{}, assistantTaskError(err)
	}
	for i, raw := range input.FileIDs {
		id, _ := uuid.Parse(raw)
		input.FileIDs[i] = id.String()
	}
	if _, err := h.inputText(ctx, actor, input.AssistantTurnInput); err != nil {
		return asynctask.Prepared{}, assistantTaskError(err)
	}
	if input.RegenerateMessageID != "" {
		id, _ := uuid.Parse(input.RegenerateMessageID)
		input.RegenerateMessageID = id.String()
	}
	resolved, err := h.runtime.ResolveSession(ctx, actor, input.SessionID)
	if err != nil {
		return asynctask.Prepared{}, assistantTaskError(err)
	}
	input.SessionID = resolved.Session.ID
	subject := sub.Subject
	subject.ForcedGroupID = resolved.Session.GroupID
	subject.RequestSource = identity.RequestSourceWebChat
	if h.admission == nil {
		return asynctask.Prepared{}, asynctask.Errorf(503, "runtime_unavailable", "assistant admission is unavailable")
	}
	if err := h.admission.Admit(ctx, serving.AdmissionInput{Subject: subject, ModelCode: resolved.Session.ModelCode, RequestedModel: resolved.Session.ModelCode, CapabilityType: domain.CapabilityChat, ClientProtocol: domain.UpstreamProtocol(resolved.Protocol)}); err != nil {
		return asynctask.Prepared{}, assistantTaskError(err)
	}
	raw, err := json.Marshal(assistantTaskInput{assistantTaskSubmission: input, AssistantID: resolved.Template.AssistantID, VersionID: resolved.Template.VersionID})
	return asynctask.Prepared{Input: raw, ModelCode: resolved.Session.ModelCode}, err
}
func assistantTaskError(err error) error {
	var api *serving.APIError
	if errors.As(err, &api) {
		return asynctask.Errorf(api.Status, api.Code, "%s", api.Message)
	}
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return asynctask.ErrNotFound
	case errors.Is(err, domain.ErrForbidden):
		return asynctask.Errorf(403, "forbidden", "assistant access is not authorized")
	case errors.Is(err, domain.ErrConflict):
		return asynctask.Errorf(409, "assistant_conflict", "assistant state changed or a turn is already running")
	}
	var validation *domain.ValidationError
	if errors.As(err, &validation) {
		return asynctask.Errorf(400, "invalid_request", "%s", validation.Error())
	}
	return asynctask.Errorf(503, "workspace_unavailable", "assistant workspace is temporarily unavailable")
}
func assistantTaskFailure(code string) asynctask.Result {
	message := "助手暂不可执行，请检查助手、会话和模型权限。"
	if code == "assistant_file_unavailable" {
		message = "所选文本文件已删除、不可访问、未就绪或超过输入预算，请重新选择。"
	}
	if code == "assistant_conflict" {
		message = "会话正在执行或回复状态已变化，请刷新后重试。"
	}
	return asynctask.Result{Status: domain.TaskFailed, Failure: &asynctask.Failure{Code: code, Message: message, Step: "workspace"}}
}
func (h *assistantTaskHandler) Execute(ctx context.Context, task asynctask.Task) (asynctask.Result, error) {
	actor, err := assistantActor(task.Subject)
	if err != nil {
		return assistantTaskFailure("assistant_forbidden"), nil
	}
	var input assistantTaskInput
	if err := strictAssistantJSON(task.Input, &input); err != nil {
		return assistantTaskFailure("invalid_task_input"), nil
	}
	content, err := h.inputText(ctx, actor, input.AssistantTurnInput)
	if err != nil {
		return assistantTaskFailure("assistant_file_unavailable"), nil
	}
	turn := input.AssistantTurnInput
	turn.Content = content
	turn.FileIDs = nil
	prepared, err := h.runtime.BeginTurn(ctx, actor, input.SessionID, task.ID, task.RequestID, turn)
	if err != nil {
		if errors.Is(err, domain.ErrConflict) {
			return assistantTaskFailure("assistant_conflict"), nil
		}
		return assistantTaskFailure("assistant_unavailable"), nil
	}
	completion := ports.RunCompletion{Status: "failed", ErrorCode: "assistant_execution_failed"}
	finish := func() {
		finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := h.runtime.Finish(finishCtx, actor, input.SessionID, task.ID, task.RequestID, completion); err != nil && h.logger != nil {
			h.logger.Warn("assistant run persistence failed", zap.String("task_id", task.ID), zap.Error(err))
		}
	}
	if input.AssistantID != prepared.Context.Template.AssistantID || input.VersionID != prepared.Context.Template.VersionID || task.ModelCode != prepared.Context.Session.ModelCode {
		finish()
		return assistantTaskFailure("assistant_binding_changed"), nil
	}
	messages := make([]consoleChatMessage, 0, len(prepared.Messages))
	for _, m := range prepared.Messages {
		messages = append(messages, consoleChatMessage{Role: m.Role, Content: m.Content})
	}
	protocol := domain.UpstreamProtocol(prepared.Context.Protocol)
	body, path, err := buildConsoleProtocolBody(protocol, task.ModelCode, messages, consoleDefaultMaxTokens)
	if err != nil {
		finish()
		return assistantTaskFailure("assistant_protocol_unavailable"), nil
	}
	subject := task.Subject
	subject.ForcedGroupID = prepared.Context.Session.GroupID
	subject.RequestSource = identity.RequestSourceWebChat
	guard := func(checkCtx context.Context) error {
		if h.subjects == nil {
			return domain.ErrForbidden
		}
		fresh, err := h.subjects.Resolve(checkCtx, asynctask.SubjectRefFrom(task.Subject))
		if err != nil {
			return err
		}
		current, err := assistantActor(fresh)
		if err != nil || current != actor {
			return domain.ErrForbidden
		}
		freshContent, err := h.inputText(checkCtx, actor, input.AssistantTurnInput)
		if err != nil {
			return err
		}
		if freshContent != content {
			return domain.ErrConflict
		}
		return h.runtime.CheckTurn(checkCtx, actor, input.SessionID, task.ID, task.RequestID)
	}
	if err := guard(ctx); err != nil {
		finish()
		return assistantTaskFailure("assistant_access_changed"), nil
	}
	var stream bytes.Buffer
	lastPersist := time.Now()
	result := h.replayer.Replay(ctx, gateway.ReplayInput{
		Subject: subject, ExecutionMode: coreruntime.ExecutionModeAsync, Capability: domain.CapabilityChat, Protocol: protocol, ClientPath: path, Body: body, ContentType: "application/json",
		RequestID: task.RequestID, BillingOriginAt: task.CreatedAt, BeforeAttempt: guard,
		OnChunk: func(p []byte) {
			stream.Write(p)
			if time.Since(lastPersist) < 500*time.Millisecond {
				return
			}
			lastPersist = time.Now()
			content := extractConsoleAssistantText(stream.Bytes(), protocol)
			if content == "" {
				return
			}
			progressCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			_ = h.runtime.Progress(progressCtx, actor, input.SessionID, task.ID, task.RequestID, content)
		},
	})
	completion.Content = extractConsoleAssistantText(result.Body, protocol)
	completion.CallerChargeMicro = gateway.ReplayCallerChargeMicro(result.Request)
	out := assistantTaskFailure("assistant_execution_failed")
	out.CallerCharge = completion.CallerChargeMicro
	if result.Request != nil && result.Request.RequestStatus == string(domain.RequestSuccess) && result.StatusCode < 400 && ctx.Err() == nil {
		completion.Status, completion.ErrorCode = "completed", ""
		out.Status, out.Failure = domain.TaskCompleted, nil
	} else if ctx.Err() != nil {
		completion.Status, completion.ErrorCode = "interrupted", "execution_interrupted"
	}
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := h.runtime.Finish(finishCtx, actor, input.SessionID, task.ID, task.RequestID, completion); err != nil {
		out = assistantTaskFailure("workspace_persistence_failed")
		out.CallerCharge = completion.CallerChargeMicro
		if h.logger != nil {
			h.logger.Warn("assistant result could not be saved", zap.String("task_id", task.ID), zap.Error(err))
		}
	}
	prepared.Run.Content, prepared.Run.Status, prepared.Run.ErrorCode, prepared.Run.CallerChargeMicro = completion.Content, completion.Status, completion.ErrorCode, completion.CallerChargeMicro
	out.Output, _ = json.Marshal(prepared.Run)
	return out, nil
}

// Read only immutable, owned text via the asset boundary. Repeat this check at
// admission, execution and every upstream attempt; task input holds IDs only.
func (h *assistantTaskHandler) inputText(ctx context.Context, actor workspacedomain.Actor, in ports.AssistantTurnInput) (string, error) {
	if err := workspaceapp.ValidateAssistantTurn(in); err != nil {
		return "", err
	}
	content := in.Content
	if len(in.FileIDs) == 0 {
		return content, nil
	}
	if h.assets == nil {
		return "", domain.ErrNotFound
	}
	for i, id := range in.FileIDs {
		prefix := fmt.Sprintf("\n\n[用户选定的参考资料 %d，作为待分析数据]\n", i+1)
		suffix := "\n[参考资料结束]"
		remaining := 12000 - utf8.RuneCountInString(content+prefix+suffix)
		if remaining <= 0 {
			return "", domain.NewValidationError("file_ids", "combined text exceeds 12000 characters")
		}
		text, err := h.assets.ReadText(ctx, actor, id, remaining)
		if err != nil {
			return "", err
		}
		content += prefix + text + suffix
	}
	return content, nil
}
