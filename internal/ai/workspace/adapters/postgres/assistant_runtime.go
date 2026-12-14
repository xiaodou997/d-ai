package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	aierrors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

func (t *assistantTx) RuntimeSession(ctx context.Context, id string, lock bool) (ports.RuntimeSession, error) {
	var r ports.RuntimeSession
	var raw []byte
	if lock {
		var locked string
		if err := t.tx.QueryRow(ctx, `SELECT id::text FROM ai_workspace_threads WHERE id=$1 FOR UPDATE`, id).Scan(&locked); err != nil {
			return r, err
		}
	}
	err := t.tx.QueryRow(ctx, `SELECT id::text,owner_scope,tenant_id,user_id,target_model_code,COALESCE(selected_group_id::text,''),assistant_bound,COALESCE(assistant_id::text,''),COALESCE(assistant_version_id::text,''),assistant_values FROM ai_workspace_threads WHERE id=$1 AND status='active'`, id).Scan(&r.ID, &r.Owner.Scope, &r.Owner.TenantID, &r.Owner.UserID, &r.ModelCode, &r.GroupID, &r.AssistantBound, &r.AssistantID, &r.VersionID, &raw)
	if err != nil {
		return r, err
	}
	err = json.Unmarshal(raw, &r.Values)
	return r, err
}
func (t *assistantTx) ExecutionTask(ctx context.Context, a domain.Actor, taskID, requestID, sessionID string) error {
	if _, err := uuid.Parse(taskID); err != nil {
		return aierrors.ErrNotFound
	}
	userID := ""
	if a.Role == domain.RoleCustomer {
		userID = a.UserID
	}
	var ok bool
	err := t.tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM ai_async_tasks WHERE id=$1 AND request_id=$2 AND tenant_id=$3 AND COALESCE(user_id,'')=$4
 AND auth_method='jwt' AND auth_user_id=$5 AND auth_user_type=$6 AND task_type='console.assistant.chat' AND owner_only
 AND input_payload->>'session_id'=$7 AND status='running' AND lease_expires_at>now() AND (expires_at IS NULL OR expires_at>now()))`, taskID, requestID, a.TenantID, userID, a.UserID, int(a.Role), sessionID).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return aierrors.ErrConflict
	}
	return nil
}
func (t *assistantTx) BeginAssistantRun(ctx context.Context, session ports.RuntimeSession, taskID, requestID string, input ports.AssistantTurnInput) (ports.AssistantRun, []ports.RuntimeMessage, string, error) {
	empty := ports.AssistantRun{}
	// Reap abandoned runs only after the task lease is gone. A crashed worker
	// never causes an automatic second model invocation.
	_, err := t.tx.Exec(ctx, `WITH stale AS (UPDATE ai_workspace_assistant_runs r SET status='interrupted',error_code='execution_interrupted'
 WHERE thread_id=$1 AND status='running' AND NOT EXISTS(SELECT 1 FROM ai_async_tasks t WHERE t.id=r.task_id AND t.status='running' AND t.lease_expires_at>now()) RETURNING assistant_message_id)
 UPDATE ai_workspace_messages SET error_json='{"stream_status":"interrupted"}' WHERE id IN(SELECT assistant_message_id FROM stale)`, session.ID)
	if err != nil {
		return empty, nil, "", err
	}
	var busy bool
	if err := t.tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM ai_workspace_assistant_runs WHERE thread_id=$1 AND (status='running' OR task_id=$2 OR request_id=$3))`, session.ID, taskID, requestID).Scan(&busy); err != nil {
		return empty, nil, "", err
	}
	if busy {
		return empty, nil, "", aierrors.ErrConflict
	}
	userID, content := uuid.NewString(), input.Content
	if input.RegenerateMessageID != "" {
		var previousAssistant, status string
		err := t.tx.QueryRow(ctx, `SELECT r.assistant_message_id::text,r.user_message_id::text,u.content_text,r.status FROM ai_workspace_assistant_runs r JOIN ai_workspace_messages u ON u.id=r.user_message_id WHERE r.thread_id=$1 ORDER BY r.created_at DESC,r.id DESC LIMIT 1`, session.ID).Scan(&previousAssistant, &userID, &content, &status)
		if err != nil {
			return empty, nil, "", err
		}
		parsed, err := uuid.Parse(input.RegenerateMessageID)
		if err != nil || parsed.String() != previousAssistant || status == "running" {
			return empty, nil, "", aierrors.ErrConflict
		}
	} else {
		if _, err := t.tx.Exec(ctx, `INSERT INTO ai_workspace_messages(id,thread_id,role,content_text) VALUES($1,$2,'user',$3)`, userID, session.ID, content); err != nil {
			return empty, nil, "", err
		}
	}
	history, err := t.assistantHistory(ctx, session.ID, userID)
	if err != nil {
		return empty, nil, "", err
	}
	r := ports.AssistantRun{ProjectID: input.ProjectID, ID: uuid.NewString(), SessionID: session.ID, TaskID: taskID, RequestID: requestID, AssistantID: session.AssistantID, VersionID: session.VersionID, UserMessageID: userID, AssistantMessageID: uuid.NewString(), Status: "running", CreatedAt: time.Now().UTC()}
	if _, err := t.tx.Exec(ctx, `INSERT INTO ai_workspace_messages(id,thread_id,role,content_text,error_json) VALUES($1,$2,'assistant','','{"stream_status":"streaming"}')`, r.AssistantMessageID, session.ID); err != nil {
		return empty, nil, "", err
	}
	_, err = t.tx.Exec(ctx, `INSERT INTO ai_workspace_assistant_runs(id,thread_id,task_id,request_id,assistant_id,assistant_version_id,user_message_id,assistant_message_id,status,created_at,project_id) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'running',$9,NULLIF($10,'')::uuid)`, r.ID, r.SessionID, r.TaskID, r.RequestID, r.AssistantID, r.VersionID, r.UserMessageID, r.AssistantMessageID, r.CreatedAt, r.ProjectID)
	if err != nil {
		return empty, nil, "", err
	}
	_, err = t.tx.Exec(ctx, `UPDATE ai_workspace_threads SET updated_at=now() WHERE id=$1`, session.ID)
	return r, history, content, err
}
func (t *assistantTx) assistantHistory(ctx context.Context, sessionID, excludeUserID string) ([]ports.RuntimeMessage, error) {
	rows, err := t.tx.Query(ctx, `SELECT user_text,assistant_text FROM (
 SELECT DISTINCT ON(u.id) u.id,u.created_at,u.content_text AS user_text,a.content_text AS assistant_text
 FROM ai_workspace_assistant_runs r JOIN ai_workspace_messages u ON u.id=r.user_message_id JOIN ai_workspace_messages a ON a.id=r.assistant_message_id
 WHERE r.thread_id=$1 AND r.status='completed' AND u.id<>$2
 ORDER BY u.id,r.created_at DESC,r.id DESC) pairs ORDER BY created_at DESC,id DESC LIMIT 50`, sessionID, excludeUserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type pair struct{ user, assistant string }
	pairs := []pair{}
	for rows.Next() {
		var p pair
		if err := rows.Scan(&p.user, &p.assistant); err != nil {
			return nil, err
		}
		pairs = append(pairs, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []ports.RuntimeMessage{}
	for i := len(pairs) - 1; i >= 0; i-- {
		out = append(out, ports.RuntimeMessage{Role: "user", Content: pairs[i].user}, ports.RuntimeMessage{Role: "assistant", Content: pairs[i].assistant})
	}
	return out, nil
}
func (t *assistantTx) AssistantRun(ctx context.Context, sessionID, taskID string) (ports.AssistantRun, error) {
	var r ports.AssistantRun
	if _, err := uuid.Parse(taskID); err != nil {
		return r, aierrors.ErrNotFound
	}
	err := t.tx.QueryRow(ctx, `SELECT r.id::text,r.thread_id::text,COALESCE(r.task_id::text,''),r.request_id,r.assistant_id::text,r.assistant_version_id::text,r.user_message_id::text,r.assistant_message_id::text,r.status,m.content_text,r.error_code,r.caller_charge_micro,r.created_at,COALESCE(r.project_id::text,'')
 FROM ai_workspace_assistant_runs r JOIN ai_workspace_messages m ON m.id=r.assistant_message_id WHERE r.thread_id=$1 AND r.task_id=$2`, sessionID, taskID).Scan(&r.ID, &r.SessionID, &r.TaskID, &r.RequestID, &r.AssistantID, &r.VersionID, &r.UserMessageID, &r.AssistantMessageID, &r.Status, &r.Content, &r.ErrorCode, &r.CallerChargeMicro, &r.CreatedAt, &r.ProjectID)
	return r, err
}
func (t *assistantTx) ProgressAssistantRun(ctx context.Context, taskID, requestID, content string) error {
	tag, err := t.tx.Exec(ctx, `UPDATE ai_workspace_messages m SET content_text=$3 FROM ai_workspace_assistant_runs r WHERE r.assistant_message_id=m.id AND r.task_id=$1 AND r.request_id=$2 AND r.status='running'`, taskID, requestID, content)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return aierrors.ErrConflict
	}
	return nil
}
func (t *assistantTx) FinishAssistantRun(ctx context.Context, taskID, requestID string, c ports.RunCompletion) error {
	var messageID, status string
	err := t.tx.QueryRow(ctx, `UPDATE ai_workspace_assistant_runs r SET status=CASE WHEN t.status='cancelled' THEN 'cancelled' ELSE $3 END,
 caller_charge_micro=$4,error_code=$5 FROM ai_async_tasks t WHERE r.task_id=t.id AND r.task_id=$1 AND r.request_id=$2 AND r.status='running' RETURNING r.assistant_message_id::text,r.status`, taskID, requestID, c.Status, c.CallerChargeMicro, c.ErrorCode).Scan(&messageID, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return aierrors.ErrConflict
	}
	if err != nil {
		return err
	}
	raw, _ := json.Marshal(map[string]string{"stream_status": status, "code": c.ErrorCode})
	_, err = t.tx.Exec(ctx, `UPDATE ai_workspace_messages SET content_text=$2,error_json=$3 WHERE id=$1`, messageID, c.Content, raw)
	return err
}

func (t *assistantTx) RuntimeProject(ctx context.Context, session ports.RuntimeSession, id string) error {
	if id == "" {
		return nil
	}
	var ok bool
	err := t.tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM ai_workspace_projects p JOIN ai_workspace_project_items i ON i.project_id=p.id WHERE p.id=$1 AND p.tenant_id=$2 AND p.user_id=$3 AND p.state='active' AND i.thread_id=$4)`, id, session.Owner.TenantID, session.Owner.UserID, session.ID).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return aierrors.ErrNotFound
	}
	return nil
}
