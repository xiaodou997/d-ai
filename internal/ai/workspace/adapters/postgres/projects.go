package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	aierrors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace/application"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

type ProjectStore struct {
	pool   *pgxpool.Pool
	assets *AssetStore
}

func NewProjectStore(pool *pgxpool.Pool) *ProjectStore {
	return &ProjectStore{pool, NewAssetStore(pool)}
}

var _ ports.ProjectStore = (*ProjectStore)(nil)

func (s *ProjectStore) check(ctx context.Context, a domain.Actor) error {
	if !a.Valid() || a.Role != domain.RoleCustomer {
		return aierrors.ErrForbidden
	}
	_, e := s.assets.actorOwner(ctx, a)
	return e
}

const projectColumns = `id::text,title,revision,created_at,state,deleted_at`

func scanProject(row pgx.Row) (p ports.ProjectSummary, e error) {
	e = classify(row.Scan(&p.ID, &p.Title, &p.Revision, &p.CreatedAt, &p.State, &p.DeletedAt))
	return
}
func projectLock(ctx context.Context, tx pgx.Tx, a domain.Actor, id string) (ports.ProjectSummary, error) {
	return scanProject(tx.QueryRow(ctx, `SELECT `+projectColumns+` FROM ai_workspace_projects WHERE id=$1 AND tenant_id=$2 AND user_id=$3 FOR UPDATE`, id, a.TenantID, a.UserID))
}
func (s *ProjectStore) Project(ctx context.Context, a domain.Actor, id string) (ports.ProjectSummary, error) {
	if e := s.check(ctx, a); e != nil {
		return ports.ProjectSummary{}, e
	}
	return scanProject(s.pool.QueryRow(ctx, `SELECT `+projectColumns+` FROM ai_workspace_projects WHERE id=$1 AND tenant_id=$2 AND user_id=$3 AND state<>'deleted'`, id, a.TenantID, a.UserID))
}
func pageArgs(a domain.Actor, op string, p ports.PageRequest) (scope string, limit int, at *time.Time, id string, e error) {
	scope, e = application.RequestScope(a, op)
	if e != nil {
		return
	}
	var c *application.PagePosition
	limit, c, e = application.NormalizePage(p, scope)
	if c != nil {
		at = &c.CreatedAt
		id = c.ID
	}
	return
}
func finishPage[T any](items []T, positions []application.PagePosition, limit int, scope string) (out ports.Page[T], e error) {
	out.Items = items
	if len(items) > limit {
		out.Items = items[:limit]
		out.NextCursor, e = application.EncodeCursor(scope, positions[limit-1])
	}
	return
}
func (s *ProjectStore) Projects(ctx context.Context, a domain.Actor, state string, p ports.PageRequest) (ports.Page[ports.ProjectSummary], error) {
	out := ports.Page[ports.ProjectSummary]{Items: []ports.ProjectSummary{}}
	if e := s.check(ctx, a); e != nil {
		return out, e
	}
	scope, limit, at, id, e := pageArgs(a, "projects:"+state, p)
	if e != nil {
		return out, e
	}
	rows, e := s.pool.Query(ctx, `SELECT `+projectColumns+` FROM ai_workspace_projects WHERE tenant_id=$1 AND user_id=$2 AND state=$3 AND ($4::timestamptz IS NULL OR (created_at,id::text)<($4,$5)) ORDER BY created_at DESC,id DESC LIMIT $6`, a.TenantID, a.UserID, state, at, id, limit+1)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	positions := []application.PagePosition{}
	for rows.Next() {
		v, e := scanProject(rows)
		if e != nil {
			return out, e
		}
		out.Items = append(out.Items, v)
		positions = append(positions, application.PagePosition{CreatedAt: v.CreatedAt, ID: v.ID})
	}
	if e = rows.Err(); e != nil {
		return out, e
	}
	return finishPage(out.Items, positions, limit, scope)
}
func (s *ProjectStore) Apply(ctx context.Context, a domain.Actor, c ports.ContentCommand, key ports.MutationIdentity) (ports.ContentResult, error) {
	out := ports.ContentResult{}
	if e := s.check(ctx, a); e != nil {
		return out, e
	}
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return out, e
	}
	defer tx.Rollback(ctx)
	// Share locks serialize user/tenant deletion with creation and restoration.
	var actorID string
	e = tx.QueryRow(ctx, `SELECT u.user_id FROM iam_accounts u JOIN iam_tenants t ON t.tenant_id=u.tenant_id WHERE u.user_id=$1 AND u.tenant_id=$2 AND u.user_type=4 AND u.status='active' AND u.credential_state='active' AND t.status='active' FOR SHARE OF u,t`, a.UserID, a.TenantID).Scan(&actorID)
	if e != nil {
		return out, classify(e)
	}
	if _, e = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, key.Scope+":"+key.Key); e != nil {
		return out, e
	}
	var fp string
	var raw []byte
	e = tx.QueryRow(ctx, `SELECT fingerprint,result FROM ai_workspace_content_mutations WHERE scope=$1 AND key=$2 AND tenant_id=$3 AND user_id=$4`, key.Scope, key.Key, a.TenantID, a.UserID).Scan(&fp, &raw)
	if e == nil {
		if fp != key.Fingerprint {
			return out, aierrors.ErrConflict
		}
		e = json.Unmarshal(raw, &out)
		return out, e
	}
	if !errors.Is(e, pgx.ErrNoRows) {
		return out, e
	}
	switch c.Operation {
	case "create":
		p, err := scanProject(tx.QueryRow(ctx, `INSERT INTO ai_workspace_projects(tenant_id,user_id,title) VALUES($1,$2,$3) RETURNING id::text,title,revision,created_at,state,deleted_at`, a.TenantID, a.UserID, c.Title))
		out.Project = &p
		e = err
	case "rename", "state", "link", "unlink":
		p, err := projectLock(ctx, tx, a, c.ID)
		if err != nil {
			return out, err
		}
		if p.State == "deleted" {
			return out, aierrors.ErrNotFound
		}
		if e = application.CheckRevision(c.ExpectedRevision, p.Revision); e != nil {
			return out, e
		}
		changed := true
		switch c.Operation {
		case "rename":
			p.Title = c.Title
		case "state":
			p.State = c.State
		default:
			if c.Operation == "link" && p.State != "active" {
				return out, aierrors.ErrConflict
			}
			if changed, e = projectLink(ctx, tx, a, c); e != nil {
				return out, e
			}
		}
		// A replay with a new mutation key must not invalidate another editor
		// when the item is already linked. Still persist the mutation receipt.
		if changed {
			p, e = scanProject(tx.QueryRow(ctx, `UPDATE ai_workspace_projects SET title=$2,state=$3,revision=revision+1,updated_at=now(),deleted_at=CASE WHEN $3='deleted' THEN now() ELSE NULL END WHERE id=$1 RETURNING id::text,title,revision,created_at,state,deleted_at`, c.ID, p.Title, p.State))
		}
		out.Project = &p
	case "restore":
		e = restoreContent(ctx, tx, a, c)
	case "share":
		r, err := shareCandidate(ctx, tx, a, c.Share)
		if err != nil {
			return out, err
		}
		g, err := scanGrant(tx.QueryRow(ctx, `INSERT INTO ai_workspace_artifact_grants(artifact_id,file_id,tenant_id,grantor_user_id,grantee_user_id,origin_project_id,expires_at) VALUES($1,$2,$3,$4,$5,NULLIF($6,'')::uuid,$7) RETURNING id::text,artifact_id::text,COALESCE(origin_project_id::text,''),grantee_user_id,revision,created_at,expires_at,revoked_at`, r.Grant.ArtifactID, r.File.ID, a.TenantID, a.UserID, c.Share.RecipientUserID, c.Share.ProjectID, r.Grant.ExpiresAt))
		out.Grant = &g
		e = err
	case "revoke":
		g, err := scanGrant(tx.QueryRow(ctx, `SELECT `+grantColumns+` FROM ai_workspace_artifact_grants WHERE id=$1 AND tenant_id=$2 AND grantor_user_id=$3 FOR UPDATE`, c.ID, a.TenantID, a.UserID))
		if err != nil {
			return out, err
		}
		if e = application.CheckRevision(c.ExpectedRevision, g.Revision); e != nil {
			return out, e
		}
		g, e = scanGrant(tx.QueryRow(ctx, `UPDATE ai_workspace_artifact_grants SET revision=revision+CASE WHEN revoked_at IS NULL THEN 1 ELSE 0 END,revoked_at=COALESCE(revoked_at,now()) WHERE id=$1 RETURNING id::text,artifact_id::text,COALESCE(origin_project_id::text,''),grantee_user_id,revision,created_at,expires_at,revoked_at`, c.ID))
		out.Grant = &g
	default:
		return out, aierrors.ErrInvalidFieldValue
	}
	if e != nil {
		return out, classify(e)
	}
	raw, e = json.Marshal(out)
	if e != nil {
		return out, e
	}
	_, e = tx.Exec(ctx, `INSERT INTO ai_workspace_content_mutations(scope,key,fingerprint,tenant_id,user_id,result) VALUES($1,$2,$3,$4,$5,$6)`, key.Scope, key.Key, key.Fingerprint, a.TenantID, a.UserID, raw)
	if e != nil {
		return out, classify(e)
	}
	e = tx.Commit(ctx)
	return out, classify(e)
}
func projectLink(ctx context.Context, tx pgx.Tx, a domain.Actor, c ports.ContentCommand) (bool, error) {
	column := map[string]string{"thread": "thread_id", "artifact": "artifact_id", "file": "file_id"}[c.Reference.Kind]
	if column == "" {
		return false, aierrors.ErrInvalidFieldValue
	}
	if c.Operation == "unlink" {
		// Removing the sharing context is a revocation, even if later re-linked.
		if c.Reference.Kind == "artifact" {
			if _, e := tx.Exec(ctx, `UPDATE ai_workspace_artifact_grants SET revoked_at=now(),revision=revision+1 WHERE origin_project_id=$1 AND artifact_id=$2 AND revoked_at IS NULL`, c.ID, c.Reference.ResourceID); e != nil {
				return false, e
			}
		}
		tag, e := tx.Exec(ctx, `DELETE FROM ai_workspace_project_items WHERE project_id=$1 AND (($2='thread' AND thread_id=$3) OR ($2='artifact' AND artifact_id=$3) OR ($2='file' AND file_id=$3))`, c.ID, c.Reference.Kind, c.Reference.ResourceID)
		return tag.RowsAffected() != 0, e
	}
	var found string
	var e error
	switch c.Reference.Kind {
	case "thread":
		e = tx.QueryRow(ctx, `SELECT id::text FROM ai_workspace_threads WHERE id=$1 AND owner_scope='user' AND tenant_id=$2 AND user_id=$3 AND status='active' FOR KEY SHARE`, c.Reference.ResourceID, a.TenantID, a.UserID).Scan(&found)
	case "artifact":
		e = tx.QueryRow(ctx, `SELECT a.id::text FROM ai_workspace_artifacts a JOIN ai_workspace_files f ON f.id=a.file_id WHERE a.id=$1 AND a.owner_scope='user' AND a.tenant_id=$2 AND a.owner_key=$3 AND a.deleted_at IS NULL AND f.deleted_at IS NULL AND f.state='ready' AND (f.expires_at IS NULL OR f.expires_at>now()) FOR SHARE OF f,a`, c.Reference.ResourceID, a.TenantID, a.UserID).Scan(&found)
	case "file":
		e = tx.QueryRow(ctx, `SELECT id::text FROM ai_workspace_files WHERE id=$1 AND owner_scope='user' AND tenant_id=$2 AND owner_key=$3 AND deleted_at IS NULL AND state='ready' AND (expires_at IS NULL OR expires_at>now()) FOR SHARE`, c.Reference.ResourceID, a.TenantID, a.UserID).Scan(&found)
	}
	if e != nil {
		return false, classify(e)
	}
	tag, e := tx.Exec(ctx, `INSERT INTO ai_workspace_project_items(project_id,tenant_id,user_id,thread_id,artifact_id,file_id) VALUES($1,$2,$3,CASE WHEN $4='thread' THEN $5::uuid END,CASE WHEN $4='artifact' THEN $5::uuid END,CASE WHEN $4='file' THEN $5::uuid END) ON CONFLICT DO NOTHING`, c.ID, a.TenantID, a.UserID, c.Reference.Kind, c.Reference.ResourceID)
	return tag.RowsAffected() != 0, classify(e)
}
func (s *ProjectStore) ProjectItems(ctx context.Context, a domain.Actor, projectID string, p ports.PageRequest) (ports.Page[ports.ProjectItem], error) {
	out := ports.Page[ports.ProjectItem]{Items: []ports.ProjectItem{}}
	if _, e := s.Project(ctx, a, projectID); e != nil {
		return out, e
	}
	scope, limit, at, id, e := pageArgs(a, "project-items:"+projectID, p)
	if e != nil {
		return out, e
	}
	rows, e := s.pool.Query(ctx, `SELECT i.id::text,CASE WHEN i.thread_id IS NOT NULL THEN 'thread' WHEN i.artifact_id IS NOT NULL THEN 'artifact' ELSE 'file' END,COALESCE(i.thread_id,i.artifact_id,i.file_id)::text,COALESCE(t.title,f.name,af.name),i.created_at,COALESCE(t.assistant_bound,false)
 FROM ai_workspace_project_items i JOIN ai_workspace_projects p ON p.id=i.project_id
 LEFT JOIN ai_workspace_threads t ON t.id=i.thread_id AND t.status='active'
 LEFT JOIN ai_workspace_artifacts a ON a.id=i.artifact_id AND a.deleted_at IS NULL
 LEFT JOIN ai_workspace_files af ON af.id=a.file_id AND af.deleted_at IS NULL AND af.state='ready' AND (af.expires_at IS NULL OR af.expires_at>now())
 LEFT JOIN ai_workspace_files f ON f.id=i.file_id AND f.deleted_at IS NULL AND f.state='ready' AND (f.expires_at IS NULL OR f.expires_at>now())
 WHERE i.project_id=$1 AND i.tenant_id=$2 AND i.user_id=$3 AND p.state<>'deleted' AND (t.id IS NOT NULL OR af.id IS NOT NULL OR f.id IS NOT NULL)
 AND ($4::timestamptz IS NULL OR (i.created_at,i.id::text)<($4,$5)) ORDER BY i.created_at DESC,i.id DESC LIMIT $6`, projectID, a.TenantID, a.UserID, at, id, limit+1)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	positions := []application.PagePosition{}
	for rows.Next() {
		var v ports.ProjectItem
		if e = rows.Scan(&v.ID, &v.Kind, &v.ResourceID, &v.Title, &v.CreatedAt, &v.AssistantBound); e != nil {
			return out, e
		}
		out.Items = append(out.Items, v)
		positions = append(positions, application.PagePosition{CreatedAt: v.CreatedAt, ID: v.ID})
	}
	if e = rows.Err(); e != nil {
		return out, e
	}
	return finishPage(out.Items, positions, limit, scope)
}
func restoreContent(ctx context.Context, tx pgx.Tx, a domain.Actor, c ports.ContentCommand) error {
	if c.Kind == "project" {
		p, e := projectLock(ctx, tx, a, c.ID)
		if e != nil {
			return e
		}
		if e = application.CheckRevision(c.ExpectedRevision, p.Revision); e != nil {
			return e
		}
		tag, e := tx.Exec(ctx, `UPDATE ai_workspace_projects SET state='active',deleted_at=NULL,revision=revision+1,updated_at=now() WHERE id=$1 AND state='deleted' AND deleted_at>now()-interval '30 days'`, c.ID)
		if e == nil && tag.RowsAffected() == 0 {
			return aierrors.ErrNotFound
		}
		return e
	}
	var id string
	if c.Kind == "artifact" {
		// File first, as in sharing. An expired image is never restored.
		e := tx.QueryRow(ctx, `SELECT f.id::text FROM ai_workspace_files f JOIN ai_workspace_artifacts a ON a.file_id=f.id WHERE a.id=$1 AND f.owner_scope='user' AND f.tenant_id=$2 AND f.owner_key=$3 AND f.deleted_at IS NULL AND (f.expires_at IS NULL OR f.expires_at>now()) FOR SHARE OF f`, c.ID, a.TenantID, a.UserID).Scan(&id)
		if e != nil {
			return classify(e)
		}
		tag, e := tx.Exec(ctx, `UPDATE ai_workspace_artifacts SET deleted_at=NULL WHERE id=$1 AND deleted_at>now()-interval '30 days'`, c.ID)
		if e == nil && tag.RowsAffected() == 0 {
			return aierrors.ErrNotFound
		}
		return e
	}
	tag, e := tx.Exec(ctx, `UPDATE ai_workspace_files SET deleted_at=NULL WHERE id=$1 AND owner_scope='user' AND tenant_id=$2 AND owner_key=$3 AND deleted_at>now()-interval '30 days' AND (expires_at IS NULL OR expires_at>now())`, c.ID, a.TenantID, a.UserID)
	if e == nil && tag.RowsAffected() == 0 {
		return aierrors.ErrNotFound
	}
	return e
}
func (s *ProjectStore) Trash(ctx context.Context, a domain.Actor, p ports.PageRequest) (ports.Page[ports.TrashItem], error) {
	out := ports.Page[ports.TrashItem]{Items: []ports.TrashItem{}}
	if e := s.check(ctx, a); e != nil {
		return out, e
	}
	scope, limit, at, id, e := pageArgs(a, "content-trash", p)
	if e != nil {
		return out, e
	}
	rows, e := s.pool.Query(ctx, `SELECT id,kind,title,revision,deleted_at,purge_at FROM (
 SELECT id::text,'project' AS kind,title,revision,deleted_at,deleted_at+interval '30 days' AS purge_at FROM ai_workspace_projects WHERE tenant_id=$1 AND user_id=$2 AND state='deleted'
 UNION ALL SELECT a.id::text,'artifact',f.name,0,a.deleted_at,LEAST(a.deleted_at+interval '30 days',f.expires_at) FROM ai_workspace_artifacts a JOIN ai_workspace_files f ON f.id=a.file_id WHERE a.owner_scope='user' AND a.tenant_id=$1 AND a.owner_key=$2 AND a.deleted_at IS NOT NULL AND f.deleted_at IS NULL
 UNION ALL SELECT id::text,'file',name,0,deleted_at,LEAST(deleted_at+interval '30 days',expires_at) FROM ai_workspace_files WHERE owner_scope='user' AND tenant_id=$1 AND owner_key=$2 AND deleted_at IS NOT NULL
 ) q WHERE purge_at>now() AND ($3::timestamptz IS NULL OR (deleted_at,kind||':'||id)<($3,$4)) ORDER BY deleted_at DESC,kind||':'||id DESC LIMIT $5`, a.TenantID, a.UserID, at, id, limit+1)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	pos := []application.PagePosition{}
	for rows.Next() {
		var v ports.TrashItem
		if e = rows.Scan(&v.ID, &v.Kind, &v.Title, &v.Revision, &v.DeletedAt, &v.PurgeAt); e != nil {
			return out, e
		}
		out.Items = append(out.Items, v)
		pos = append(pos, application.PagePosition{CreatedAt: v.DeletedAt, ID: v.Kind + ":" + v.ID})
	}
	if e = rows.Err(); e != nil {
		return out, e
	}
	return finishPage(out.Items, pos, limit, scope)
}
func (s *ProjectStore) RequestOrigin(ctx context.Context, a domain.Actor, id string) (out ports.RequestProjectOrigin, e error) {
	if e = s.check(ctx, a); e != nil {
		return
	}
	e = s.pool.QueryRow(ctx, `SELECT r.request_id,r.id::text,r.thread_id::text,r.project_id::text,COALESCE(p.title,''),r.created_at FROM ai_workspace_assistant_runs r JOIN ai_workspace_threads t ON t.id=r.thread_id LEFT JOIN ai_workspace_projects p ON p.id=r.project_id AND p.tenant_id=t.tenant_id AND p.user_id=t.user_id AND p.state<>'deleted' WHERE r.request_id=$1 AND r.project_id IS NOT NULL AND t.owner_scope='user' AND t.tenant_id=$2 AND t.user_id=$3 AND t.status='active'`, id, a.TenantID, a.UserID).Scan(&out.RequestID, &out.RunID, &out.SessionID, &out.ProjectID, &out.ProjectTitle, &out.CreatedAt)
	return out, classify(e)
}
