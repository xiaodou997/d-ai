package console

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"xiaodou/dai/internal/ai/asynctask"
	"xiaodou/dai/internal/ai/core/identity"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace"
	workspaceapp "xiaodou/dai/internal/ai/workspace/application"
	"xiaodou/dai/internal/ai/workspace/ports"
)

type assistantTaskView struct {
	Task portalTaskDTO       `json:"task"`
	Run  *ports.AssistantRun `json:"run,omitempty"`
}

func (s *Console) handleAssistantTaskSubmit(w http.ResponseWriter, r *http.Request) {
	subject, ok := s.consoleRuntimeSubject(w, r)
	if !ok {
		return
	}
	if s.asyncTasks == nil || s.assistantRuntime == nil {
		writeErr(w, 503, BizErrInternal, "assistant tasks are unavailable")
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if err := workspaceapp.ValidateMutation(ports.Mutation{IdempotencyKey: key}, false); err != nil {
		writeConsoleImageTaskErr(w, assistantTaskError(err))
		return
	}
	var input ports.AssistantTurnInput
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 128*1024))
	if err != nil {
		writeErr(w, 400, BizErrBadRequest, "invalid request body")
		return
	}
	if err := strictAssistantJSON(raw, &input); err != nil {
		writeConsoleImageTaskErr(w, assistantTaskError(err))
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "sessionID"))
	if err != nil {
		writeErr(w, 404, BizErrNotFound, "not found")
		return
	}
	body, _ := json.Marshal(assistantTaskSubmission{SessionID: id.String(), AssistantTurnInput: input})
	created, err := s.asyncTasks.Submit(r.Context(), asynctask.SubmitRequest{Subject: *subject, Type: assistantChatTaskType, ContentType: "application/json", Body: body, IdempotencyKey: key})
	if err != nil {
		writeConsoleImageTaskErr(w, err)
		return
	}
	// Do not turn an accepted submission into an error by immediately querying
	// it. Its durable ID is sufficient for reconnects and idempotent retries.
	writeJSON(w, http.StatusAccepted, struct {
		ID        string `json:"id"`
		Duplicate bool   `json:"duplicate"`
	}{created.ID, created.Duplicate})
}
func (s *Console) assistantTaskView(ctx context.Context, subject identity.Subject, sessionID, taskID string) (assistantTaskView, error) {
	var out assistantTaskView
	sessionUUID, sessionErr := uuid.Parse(sessionID)
	taskUUID, taskErr := uuid.Parse(taskID)
	if sessionErr != nil || taskErr != nil {
		return out, asynctask.ErrNotFound
	}
	sessionID, taskID = sessionUUID.String(), taskUUID.String()
	if s.asyncTasks == nil || s.assistantRuntime == nil || s.workspaceSessions == nil {
		return out, asynctask.Errorf(503, "workspace_unavailable", "assistant tasks are unavailable")
	}
	actor, err := assistantActor(subject)
	if err != nil {
		return out, assistantTaskError(err)
	}
	session, err := s.workspaceSessions.GetChatSession(ctx, workspace.Owner{Scope: subject.Scope, TenantID: subject.TenantID, UserID: subject.UserID}, sessionID)
	if err != nil {
		return out, assistantTaskError(err)
	}
	if !session.AssistantBound {
		return out, asynctask.ErrNotFound
	}
	task, err := s.asyncTasks.Get(ctx, subject, taskID)
	if err != nil {
		return out, err
	}
	var input assistantTaskInput
	if task.Type != assistantChatTaskType || json.Unmarshal(task.Input, &input) != nil || input.SessionID != session.ID {
		return out, asynctask.ErrNotFound
	}
	out.Task = portalTaskDTOFromView(task, subject, true)
	run, err := s.assistantRuntime.Run(ctx, actor, session.ID, task.ID)
	if err == nil {
		out.Run = &run
	} else if !errors.Is(err, domain.ErrNotFound) {
		return out, assistantTaskError(err)
	}
	return out, nil
}
func (s *Console) handleAssistantTaskGet(w http.ResponseWriter, r *http.Request) {
	subject, ok := s.consoleRuntimeSubject(w, r)
	if !ok {
		return
	}
	out, err := s.assistantTaskView(r.Context(), *subject, chi.URLParam(r, "sessionID"), chi.URLParam(r, "taskID"))
	if err != nil {
		writeConsoleImageTaskErr(w, err)
		return
	}
	writeOK(w, out)
}
func (s *Console) handleAssistantTaskEvents(w http.ResponseWriter, r *http.Request) {
	subject, ok := s.consoleRuntimeSubject(w, r)
	if !ok {
		return
	}
	if s.taskSubjects == nil {
		writeErr(w, 503, BizErrInternal, "task authentication is unavailable")
		return
	}
	sessionID, taskID := chi.URLParam(r, "sessionID"), chi.URLParam(r, "taskID")
	view, err := s.assistantTaskView(r.Context(), *subject, sessionID, taskID)
	if err != nil {
		writeConsoleImageTaskErr(w, err)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, 503, BizErrInternal, "streaming unavailable")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	last := ""
	for {
		raw, _ := json.Marshal(view)
		if string(raw) != last {
			if _, err := fmt.Fprintf(w, "event: snapshot\ndata: %s\n\n", raw); err != nil {
				return
			}
			last = string(raw)
		} else {
			if _, err := io.WriteString(w, ": heartbeat\n\n"); err != nil {
				return
			}
		}
		flusher.Flush()
		if view.Task.Status != "pending" && view.Task.Status != "running" {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
		}
		// A long-lived viewer must lose access when its login is revoked too.
		fresh, err := s.taskSubjects.Resolve(r.Context(), asynctask.SubjectRefFrom(*subject))
		if err != nil {
			return
		}
		view, err = s.assistantTaskView(r.Context(), fresh, sessionID, taskID)
		if err != nil {
			return
		}
	}
}
