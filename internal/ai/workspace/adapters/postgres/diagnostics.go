package postgres

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	aierrors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace/application"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

type DiagnosticStore struct{ pool *pgxpool.Pool }

func NewDiagnosticStore(pool *pgxpool.Pool) *DiagnosticStore { return &DiagnosticStore{pool} }

var _ ports.DiagnosticStore = (*DiagnosticStore)(nil)
var _ ports.DiagnosticCapture = (*DiagnosticStore)(nil)

const diagnosticColumns = `g.id::text,g.owner_scope,g.tenant_id,g.owner_key,g.target_kind,g.target_id::text,g.grantee_admin_id,g.purpose,g.created_at,g.expires_at,g.revoked_at,g.revision,ai_workspace_diagnostic_active(g)`

func scanDiagnostic(row pgx.Row) (r ports.DiagnosticRecord, e error) {
	g := &r.Grant
	v := &r.View
	e = classify(row.Scan(&g.ID, &g.Owner.Scope, &g.Owner.TenantID, &g.Owner.UserID, &g.TargetKind, &g.TargetID, &g.GranteeAdminID, &g.Purpose, &g.CreatedAt, &g.ExpiresAt, &g.RevokedAt, &v.Revision, &v.Active))
	v.ID = g.ID
	v.TargetKind = string(g.TargetKind)
	v.TargetID = g.TargetID
	v.AdminID = g.GranteeAdminID
	v.Purpose = g.Purpose
	v.CreatedAt = g.CreatedAt
	v.ExpiresAt = g.ExpiresAt
	v.RevokedAt = g.RevokedAt
	v.Minutes = int(g.ExpiresAt.Sub(g.CreatedAt).Minutes())
	return
}
func diagnosticAccount(ctx context.Context, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, a domain.Actor, lock bool) error {
	if !a.Valid() {
		return aierrors.ErrForbidden
	}
	suffix := ""
	if lock {
		suffix = " FOR SHARE OF u"
	}
	var id string
	e := db.QueryRow(ctx, `SELECT u.user_id FROM iam_accounts u WHERE u.user_id=$1 AND u.user_type=$2 AND COALESCE(u.tenant_id,'')=$3 AND u.status='active' AND u.credential_state='active' AND (u.tenant_id IS NULL OR EXISTS(SELECT 1 FROM iam_tenants t WHERE t.tenant_id=u.tenant_id AND t.status='active'))`+suffix, a.UserID, int(a.Role), a.TenantID).Scan(&id)
	return classify(e)
}
func diagnosticEvent(ctx context.Context, tx pgx.Tx, r ports.DiagnosticRecord, actor, action, outcome string) error {
	_, e := tx.Exec(ctx, `INSERT INTO ai_workspace_content_access_events(grant_id,owner_scope,tenant_id,owner_key,grantee_admin_id,actor_id,action,outcome) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, r.Grant.ID, r.Grant.Owner.Scope, r.Grant.Owner.TenantID, r.Grant.Owner.UserID, r.Grant.GranteeAdminID, actor, action, outcome)
	return e
}
func diagnosticMutation(ctx context.Context, tx pgx.Tx, key ports.MutationIdentity) (*ports.DiagnosticGrantView, error) {
	if _, e := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, key.Scope+":"+key.Key); e != nil {
		return nil, e
	}
	var fp string
	var raw []byte
	e := tx.QueryRow(ctx, `SELECT fingerprint,result FROM ai_workspace_diagnostic_mutations WHERE scope=$1 AND key=$2`, key.Scope, key.Key).Scan(&fp, &raw)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	if fp != key.Fingerprint {
		return nil, aierrors.ErrConflict
	}
	var result ports.DiagnosticGrantView
	e = json.Unmarshal(raw, &result)
	return &result, e
}
func diagnosticMutationSave(ctx context.Context, tx pgx.Tx, a domain.Actor, key ports.MutationIdentity, v ports.DiagnosticGrantView) error {
	raw, e := json.Marshal(v)
	if e != nil {
		return e
	}
	_, e = tx.Exec(ctx, `INSERT INTO ai_workspace_diagnostic_mutations(scope,key,fingerprint,actor_id,grant_id,result) VALUES($1,$2,$3,$4,$5,$6)`, key.Scope, key.Key, key.Fingerprint, a.UserID, v.ID, raw)
	return e
}
func (s *DiagnosticStore) Create(ctx context.Context, a domain.Actor, in ports.DiagnosticConsent, key ports.MutationIdentity) (ports.DiagnosticGrantView, error) {
	empty := ports.DiagnosticGrantView{}
	owner, e := assetScope(a)
	if e != nil {
		return empty, e
	}
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return empty, e
	}
	defer tx.Rollback(ctx)
	if e = diagnosticAccount(ctx, tx, a, true); e != nil {
		return empty, e
	}
	replay, e := diagnosticMutation(ctx, tx, key)
	if e != nil {
		return empty, e
	}
	if replay != nil {
		return *replay, nil
	}
	var valid bool
	if e = tx.QueryRow(ctx, `SELECT ai_workspace_diagnostic_target_live($1,$2,$3,$4,$5)`, owner.Scope, owner.TenantID, owner.UserID, in.TargetKind, in.TargetID).Scan(&valid); e != nil {
		return empty, e
	}
	if !valid {
		return empty, aierrors.ErrNotFound
	}
	var expiry *time.Time
	switch in.TargetKind {
	case "file", "artifact":
		e = tx.QueryRow(ctx, `SELECT f.expires_at FROM ai_workspace_files f WHERE ($1='file' AND f.id=$2::uuid) OR ($1='artifact' AND f.id=(SELECT file_id FROM ai_workspace_artifacts WHERE id=$2::uuid)) FOR SHARE OF f`, in.TargetKind, in.TargetID).Scan(&expiry)
	case "task":
		e = tx.QueryRow(ctx, `SELECT expires_at FROM ai_async_tasks WHERE id=$1 FOR SHARE`, in.TargetID).Scan(&expiry)
	}
	if e != nil {
		return empty, classify(e)
	}
	var id string
	e = tx.QueryRow(ctx, `INSERT INTO ai_workspace_diagnostic_grants(owner_scope,tenant_id,owner_user_id,created_by,grantee_admin_id,target_kind,target_id,purpose,expires_at) VALUES($1,$2,NULLIF($3,''),$4,$5,$6,$7,$8,LEAST(now()+$9*interval '1 minute',$10::timestamptz)) RETURNING id::text`, owner.Scope, owner.TenantID, owner.UserID, a.UserID, in.AdminID, in.TargetKind, in.TargetID, in.Purpose, in.Minutes, expiry).Scan(&id)
	if e != nil {
		return empty, classify(e)
	}
	r, e := scanDiagnostic(tx.QueryRow(ctx, `SELECT `+diagnosticColumns+` FROM ai_workspace_diagnostic_grants g WHERE g.id=$1`, id))
	if e != nil {
		return empty, e
	}
	if !r.View.Active {
		return empty, aierrors.ErrNotFound
	}
	if e = diagnosticEvent(ctx, tx, r, a.UserID, "grant", "allowed"); e != nil {
		return empty, e
	}
	if e = diagnosticMutationSave(ctx, tx, a, key, r.View); e != nil {
		return empty, e
	}
	e = tx.Commit(ctx)
	return r.View, e
}
func (s *DiagnosticStore) Revoke(ctx context.Context, a domain.Actor, id string, m ports.Mutation, key ports.MutationIdentity) (ports.DiagnosticGrantView, error) {
	empty := ports.DiagnosticGrantView{}
	owner, e := assetScope(a)
	if e != nil {
		return empty, e
	}
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return empty, e
	}
	defer tx.Rollback(ctx)
	if e = diagnosticAccount(ctx, tx, a, true); e != nil {
		return empty, e
	}
	replay, e := diagnosticMutation(ctx, tx, key)
	if e != nil {
		return empty, e
	}
	if replay != nil {
		return *replay, nil
	}
	r, e := scanDiagnostic(tx.QueryRow(ctx, `SELECT `+diagnosticColumns+` FROM ai_workspace_diagnostic_grants g WHERE g.id=$1 AND g.owner_scope=$2 AND g.tenant_id=$3 AND g.owner_key=$4 FOR UPDATE`, id, owner.Scope, owner.TenantID, owner.UserID))
	if e != nil {
		return empty, e
	}
	if e = application.CheckRevision(m.ExpectedRevision, r.View.Revision); e != nil {
		return empty, e
	}
	_, e = tx.Exec(ctx, `UPDATE ai_workspace_diagnostic_grants SET revoked_at=COALESCE(revoked_at,clock_timestamp()),revision=revision+1 WHERE id=$1`, id)
	if e != nil {
		return empty, e
	}
	r, e = scanDiagnostic(tx.QueryRow(ctx, `SELECT `+diagnosticColumns+` FROM ai_workspace_diagnostic_grants g WHERE g.id=$1`, id))
	if e != nil {
		return empty, e
	}
	if e = diagnosticEvent(ctx, tx, r, a.UserID, "revoke", "allowed"); e != nil {
		return empty, e
	}
	if e = diagnosticMutationSave(ctx, tx, a, key, r.View); e != nil {
		return empty, e
	}
	e = tx.Commit(ctx)
	return r.View, e
}
func (s *DiagnosticStore) Grants(ctx context.Context, a domain.Actor, p ports.PageRequest) (ports.Page[ports.DiagnosticGrantView], error) {
	out := ports.Page[ports.DiagnosticGrantView]{Items: []ports.DiagnosticGrantView{}}
	if e := diagnosticAccount(ctx, s.pool, a, false); e != nil {
		return out, e
	}
	scope, limit, at, id, e := pageArgs(a, "diagnostic-grants", p)
	if e != nil {
		return out, e
	}
	ownerKey := a.UserID
	if a.Role == domain.RoleTenant {
		ownerKey = ""
	}
	rows, e := s.pool.Query(ctx, `SELECT `+diagnosticColumns+` FROM ai_workspace_diagnostic_grants g WHERE (($1 AND g.grantee_admin_id=$2) OR (NOT $1 AND g.tenant_id=$3 AND g.owner_key=$4)) AND ($5::timestamptz IS NULL OR (g.created_at,g.id::text)<($5,$6)) ORDER BY g.created_at DESC,g.id DESC LIMIT $7`, a.IsPlatform(), a.UserID, a.TenantID, ownerKey, at, id, limit+1)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	pos := []application.PagePosition{}
	for rows.Next() {
		r, e := scanDiagnostic(rows)
		if e != nil {
			return out, e
		}
		out.Items = append(out.Items, r.View)
		pos = append(pos, application.PagePosition{CreatedAt: r.View.CreatedAt, ID: r.View.ID})
	}
	if e = rows.Err(); e != nil {
		return out, e
	}
	return finishPage(out.Items, pos, limit, scope)
}
func (s *DiagnosticStore) Events(ctx context.Context, a domain.Actor, p ports.PageRequest) (ports.Page[ports.ContentAccessEvent], error) {
	out := ports.Page[ports.ContentAccessEvent]{Items: []ports.ContentAccessEvent{}}
	if e := diagnosticAccount(ctx, s.pool, a, false); e != nil {
		return out, e
	}
	scope, limit, at, id, e := pageArgs(a, "content-access-events", p)
	if e != nil {
		return out, e
	}
	ownerKey := a.UserID
	if a.Role == domain.RoleTenant {
		ownerKey = ""
	}
	rows, e := s.pool.Query(ctx, `SELECT id::text,grant_id::text,actor_id,action,outcome,created_at FROM ai_workspace_content_access_events WHERE (($1 AND grantee_admin_id=$2) OR (NOT $1 AND tenant_id=$3 AND owner_key=$4)) AND ($5::timestamptz IS NULL OR (created_at,id::text)<($5,$6)) ORDER BY created_at DESC,id DESC LIMIT $7`, a.IsPlatform(), a.UserID, a.TenantID, ownerKey, at, id, limit+1)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	pos := []application.PagePosition{}
	for rows.Next() {
		var v ports.ContentAccessEvent
		if e = rows.Scan(&v.ID, &v.GrantID, &v.ActorID, &v.Action, &v.Outcome, &v.CreatedAt); e != nil {
			return out, e
		}
		out.Items = append(out.Items, v)
		pos = append(pos, application.PagePosition{CreatedAt: v.CreatedAt, ID: v.ID})
	}
	if e = rows.Err(); e != nil {
		return out, e
	}
	return finishPage(out.Items, pos, limit, scope)
}
func diagnosticAllowed(a domain.Actor, r ports.DiagnosticRecord) bool {
	return a.IsPlatform() && r.View.Active && r.Grant.GranteeAdminID == a.UserID
}
func (s *DiagnosticStore) Read(ctx context.Context, a domain.Actor, id, reference, action string) (ports.DiagnosticRead, error) {
	out := ports.DiagnosticRead{}
	if !a.IsPlatform() {
		return out, aierrors.ErrForbidden
	}
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return out, e
	}
	defer tx.Rollback(ctx)
	if e = diagnosticAccount(ctx, tx, a, false); e != nil {
		return out, e
	}
	r, e := scanDiagnostic(tx.QueryRow(ctx, `SELECT `+diagnosticColumns+` FROM ai_workspace_diagnostic_grants g WHERE g.id=$1 FOR SHARE OF g`, id))
	if e != nil {
		return out, e
	}
	out.Record = r
	deny := func() (ports.DiagnosticRead, error) {
		if e := diagnosticEvent(ctx, tx, r, a.UserID, action, "denied"); e != nil {
			return ports.DiagnosticRead{}, e
		}
		if e := tx.Commit(ctx); e != nil {
			return ports.DiagnosticRead{}, e
		}
		return ports.DiagnosticRead{}, aierrors.ErrNotFound
	}
	if !diagnosticAllowed(a, r) {
		return deny()
	}
	if reference != "" && action != "download" {
		var compressed []byte
		e = tx.QueryRow(ctx, `SELECT p.content_gzip FROM ai_workspace_diagnostic_payloads p JOIN ai_workspace_diagnostic_captures c ON c.request_id=p.request_id WHERE c.grant_id=$1 AND p.request_id=$2 AND p.created_at>clock_timestamp()-interval '1 hour'`, id, reference).Scan(&compressed)
		if e != nil {
			if errors.Is(e, pgx.ErrNoRows) {
				return deny()
			}
			return out, e
		}
		z, e := gzip.NewReader(bytes.NewReader(compressed))
		if e != nil {
			return out, e
		}
		raw, e := io.ReadAll(io.LimitReader(z, (1<<20)+1))
		_ = z.Close()
		if e != nil {
			return out, e
		}
		if len(raw) > 1<<20 {
			return deny()
		}
		out.Content = raw
	} else {
		switch r.Grant.TargetKind {
		case domain.KindThread:
			rows, err := tx.Query(ctx, `SELECT role,CASE WHEN octet_length(content_text)<=12000 THEN content_text ELSE left(content_text,3000)||'…' END FROM ai_workspace_messages WHERE thread_id=$1 AND role IN ('user','assistant') ORDER BY created_at DESC,id DESC LIMIT 51`, r.Grant.TargetID)
			if err != nil {
				return out, err
			}
			type message struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			}
			messages := []message{}
			for rows.Next() {
				var m message
				if err = rows.Scan(&m.Role, &m.Content); err != nil {
					rows.Close()
					return out, err
				}
				messages = append(messages, m)
			}
			err = rows.Err()
			rows.Close()
			if err != nil {
				return out, err
			}
			more := len(messages) > 50
			if more {
				messages = messages[:50]
			}
			out.Content, _ = json.Marshal(map[string]any{"messages": messages, "has_more": more})
		case domain.KindTask:
			e = tx.QueryRow(ctx, `SELECT jsonb_build_object('status',status,'model',model_code,'input',CASE WHEN octet_length(input_payload::text)<=400000 THEN input_payload ELSE '{"content_omitted":"large input"}'::jsonb END,'output',CASE WHEN octet_length(result_payload::text)<=400000 THEN result_payload ELSE '{"content_omitted":"large output"}'::jsonb END,'error_code',error_code) FROM ai_async_tasks WHERE id=$1`, r.Grant.TargetID).Scan(&out.Content)
		case domain.KindFile, domain.KindArtifact:
			f, err := scanFile(tx.QueryRow(ctx, `SELECT `+fileColumns+` FROM ai_workspace_files f WHERE ($1='file' AND f.id=$2::uuid) OR ($1='artifact' AND f.id=(SELECT file_id FROM ai_workspace_artifacts WHERE id=$2::uuid))`, string(r.Grant.TargetKind), r.Grant.TargetID))
			e = err
			out.File = &f
		default:
			return deny()
		}
	}
	if e != nil {
		if errors.Is(e, pgx.ErrNoRows) {
			return deny()
		}
		return out, e
	}
	if action == "download" && (out.File == nil || reference != out.File.ID) {
		return deny()
	}
	// Authorization is checked again after sanitizing or reading the file; audit
	// success is recorded at that final boundary, not merely on fetching metadata.
	e = tx.Commit(ctx)
	return out, e
}
func (s *DiagnosticStore) ConfirmRead(ctx context.Context, a domain.Actor, id, action string) error {
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	if e = diagnosticAccount(ctx, tx, a, false); e != nil {
		return e
	}
	r, e := scanDiagnostic(tx.QueryRow(ctx, `SELECT `+diagnosticColumns+` FROM ai_workspace_diagnostic_grants g WHERE g.id=$1 FOR SHARE OF g`, id))
	if e != nil {
		return e
	}
	outcome := "allowed"
	if !diagnosticAllowed(a, r) {
		outcome = "denied"
	}
	if e = diagnosticEvent(ctx, tx, r, a.UserID, action, outcome); e != nil {
		return e
	}
	if e = tx.Commit(ctx); e != nil {
		return e
	}
	if outcome == "denied" {
		return aierrors.ErrNotFound
	}
	return nil
}

// Determine candidate IDs through the target index before evaluating live
// consent. Keep the same authorization predicates used by the capture writer.
func (s *DiagnosticStore) CaptureGrants(ctx context.Context, request string) ([]string, error) {
	rows, e := s.pool.Query(ctx, `WITH targets(kind,id) AS (
 SELECT 'thread',workspace_thread_id FROM ai_request_keys WHERE request_id=$1 AND workspace_thread_id IS NOT NULL
 UNION ALL SELECT 'thread',thread_id FROM ai_workspace_assistant_runs WHERE request_id=$1
 UNION ALL SELECT 'task',id FROM ai_async_tasks WHERE request_id=$1
), candidates AS MATERIALIZED (
 SELECT g AS grant_row FROM ai_workspace_diagnostic_grants g
 WHERE g.revoked_at IS NULL AND (g.target_kind,g.target_id) IN (SELECT kind,id FROM targets)
)
SELECT (grant_row).id::text FROM candidates
WHERE ai_workspace_diagnostic_request_matches(grant_row,$1) AND ai_workspace_diagnostic_active(grant_row)
ORDER BY (grant_row).id LIMIT 20`, request)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			return nil, e
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
func (s *DiagnosticStore) Capture(ctx context.Context, request string, ids []string, raw []byte) error {
	if len(ids) == 0 || len(raw) > 1<<20 {
		return nil
	}
	var compressed bytes.Buffer
	z := gzip.NewWriter(&compressed)
	if _, e := z.Write(application.ScrubDiagnosticJSON(raw)); e != nil {
		return e
	}
	if e := z.Close(); e != nil {
		return e
	}
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	rows, e := tx.Query(ctx, `SELECT `+diagnosticColumns+` FROM ai_workspace_diagnostic_grants g WHERE g.id=ANY($1::uuid[]) AND ai_workspace_diagnostic_active(g) AND ai_workspace_diagnostic_request_matches(g,$2) ORDER BY g.id FOR SHARE OF g`, ids, request)
	if e != nil {
		return e
	}
	grants := []ports.DiagnosticRecord{}
	for rows.Next() {
		g, e := scanDiagnostic(rows)
		if e != nil {
			rows.Close()
			return e
		}
		grants = append(grants, g)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return e
	}
	if len(grants) == 0 {
		return nil
	}
	g := grants[0].Grant
	_, e = tx.Exec(ctx, `INSERT INTO ai_workspace_diagnostic_payloads(request_id,owner_scope,tenant_id,owner_user_id,content_gzip) VALUES($1,$2,$3,NULLIF($4,''),$5) ON CONFLICT DO NOTHING`, request, g.Owner.Scope, g.Owner.TenantID, g.Owner.UserID, compressed.Bytes())
	if e != nil {
		return e
	}
	for _, r := range grants {
		tag, e := tx.Exec(ctx, `INSERT INTO ai_workspace_diagnostic_captures(grant_id,request_id,owner_scope,tenant_id,owner_key) VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, r.Grant.ID, request, r.Grant.Owner.Scope, r.Grant.Owner.TenantID, r.Grant.Owner.UserID)
		if e != nil {
			return e
		}
		if tag.RowsAffected() > 0 {
			if e = diagnosticEvent(ctx, tx, r, r.Grant.GranteeAdminID, "capture", "allowed"); e != nil {
				return e
			}
		}
	}
	return tx.Commit(ctx)
}
