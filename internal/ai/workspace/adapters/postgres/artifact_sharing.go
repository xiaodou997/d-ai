package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	aierrors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace/application"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

const grantColumns = `id::text,artifact_id::text,COALESCE(origin_project_id::text,''),grantee_user_id,revision,created_at,expires_at,revoked_at`

func scanGrant(row pgx.Row) (g ports.ArtifactGrantView, e error) {
	e = classify(row.Scan(&g.ID, &g.ArtifactID, &g.ProjectID, &g.RecipientUserID, &g.Revision, &g.CreatedAt, &g.ExpiresAt, &g.RevokedAt))
	return
}

func shareCandidate(ctx context.Context, tx pgx.Tx, a domain.Actor, in ports.ShareArtifact) (r ports.ShareRecord, e error) {
	var recipient string
	e = tx.QueryRow(ctx, `SELECT user_id FROM iam_accounts WHERE user_id=$1 AND tenant_id=$2 AND user_type=4 AND status='active' AND credential_state='active' AND user_id<>$3 FOR SHARE`, in.RecipientUserID, a.TenantID, a.UserID).Scan(&recipient)
	if e != nil {
		return r, classify(e)
	}
	if in.ProjectID != "" {
		var project string
		e = tx.QueryRow(ctx, `SELECT id::text FROM ai_workspace_projects WHERE id=$1 AND tenant_id=$2 AND user_id=$3 AND state<>'deleted' FOR SHARE`, in.ProjectID, a.TenantID, a.UserID).Scan(&project)
		if e != nil {
			return r, classify(e)
		}
		var linked bool
		e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM ai_workspace_project_items WHERE project_id=$1 AND artifact_id=$2)`, in.ProjectID, in.ArtifactID).Scan(&linked)
		if e != nil {
			return r, e
		}
		if !linked {
			return r, aierrors.ErrNotFound
		}
	}
	// Lock file before artifact, matching garbage collection's cascade order.
	r.File, e = scanFile(tx.QueryRow(ctx, `SELECT `+fileColumns+` FROM ai_workspace_files f WHERE f.id=(SELECT file_id FROM ai_workspace_artifacts WHERE id=$1 AND owner_scope='user' AND tenant_id=$2 AND owner_key=$3) AND f.deleted_at IS NULL AND f.state='ready' AND (f.expires_at IS NULL OR f.expires_at>now()) FOR SHARE OF f`, in.ArtifactID, a.TenantID, a.UserID))
	if e != nil {
		return r, e
	}
	e = tx.QueryRow(ctx, `SELECT kind FROM ai_workspace_artifacts WHERE id=$1 AND deleted_at IS NULL FOR SHARE`, in.ArtifactID).Scan(&r.Kind)
	if e != nil {
		return r, classify(e)
	}
	r.Grant = domain.ArtifactGrant{ArtifactID: in.ArtifactID, OriginProjectID: in.ProjectID, TenantID: a.TenantID, GrantorUserID: a.UserID, GranteeUserID: in.RecipientUserID}
	e = tx.QueryRow(ctx, `SELECT now(),LEAST(now()+$1*interval '1 day',$2::timestamptz)`, in.ExpiresInDays, r.File.ExpiresAt).Scan(&r.Grant.CreatedAt, &r.Grant.ExpiresAt)
	return r, e
}
func (s *ProjectStore) PreviewShare(ctx context.Context, a domain.Actor, in ports.ShareArtifact) (ports.ShareRecord, error) {
	if e := s.check(ctx, a); e != nil {
		return ports.ShareRecord{}, e
	}
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return ports.ShareRecord{}, e
	}
	defer tx.Rollback(ctx)
	return shareCandidate(ctx, tx, a, in)
}
func (s *ProjectStore) Grants(ctx context.Context, a domain.Actor, p ports.PageRequest) (ports.Page[ports.ArtifactGrantView], error) {
	out := ports.Page[ports.ArtifactGrantView]{Items: []ports.ArtifactGrantView{}}
	if e := s.check(ctx, a); e != nil {
		return out, e
	}
	scope, limit, at, id, e := pageArgs(a, "artifact-grants", p)
	if e != nil {
		return out, e
	}
	rows, e := s.pool.Query(ctx, `SELECT `+grantColumns+` FROM ai_workspace_artifact_grants WHERE tenant_id=$1 AND grantor_user_id=$2 AND ($3::timestamptz IS NULL OR (created_at,id::text)<($3,$4)) ORDER BY created_at DESC,id DESC LIMIT $5`, a.TenantID, a.UserID, at, id, limit+1)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	positions := []application.PagePosition{}
	for rows.Next() {
		g, e := scanGrant(rows)
		if e != nil {
			return out, e
		}
		out.Items = append(out.Items, g)
		positions = append(positions, application.PagePosition{CreatedAt: g.CreatedAt, ID: g.ID})
	}
	if e = rows.Err(); e != nil {
		return out, e
	}
	return finishPage(out.Items, positions, limit, scope)
}

// This predicate is shared by list, metadata and bytes. Pagination happens only
// after current recipient, sender, tenant, artifact and deadline checks.
const sharedFrom = ` FROM ai_workspace_artifact_grants g
 JOIN ai_workspace_artifacts a ON a.id=g.artifact_id AND a.file_id=g.file_id
 JOIN ai_workspace_files f ON f.id=g.file_id
 JOIN iam_accounts sender ON sender.user_id=g.grantor_user_id AND sender.tenant_id=g.tenant_id AND sender.user_type=4
 JOIN iam_accounts receiver ON receiver.user_id=g.grantee_user_id AND receiver.tenant_id=g.tenant_id AND receiver.user_type=4
 JOIN iam_tenants tenant ON tenant.tenant_id=g.tenant_id
 WHERE g.tenant_id=$1 AND g.grantee_user_id=$2 AND g.revoked_at IS NULL AND g.created_at<=now() AND g.expires_at>now()
 AND sender.status='active' AND sender.credential_state='active' AND receiver.status='active' AND receiver.credential_state='active' AND tenant.status='active'
 AND a.deleted_at IS NULL AND f.deleted_at IS NULL AND f.state='ready' AND (f.expires_at IS NULL OR f.expires_at>now())
 AND (g.origin_project_id IS NULL OR EXISTS(SELECT 1 FROM ai_workspace_projects p JOIN ai_workspace_project_items i ON i.project_id=p.id WHERE p.id=g.origin_project_id AND p.state<>'deleted' AND i.artifact_id=g.artifact_id))`

func (s *ProjectStore) SharedRecord(ctx context.Context, a domain.Actor, id string) (r ports.ShareRecord, e error) {
	if e = s.check(ctx, a); e != nil {
		return
	}
	f := &r.File
	g := &r.Grant
	e = s.pool.QueryRow(ctx, `SELECT `+fileColumns+`,a.kind,g.id::text,g.artifact_id::text,COALESCE(g.origin_project_id::text,''),g.tenant_id,g.grantor_user_id,g.grantee_user_id,g.created_at,g.expires_at,g.revoked_at`+sharedFrom+` AND g.id=$3`, a.TenantID, a.UserID, id).Scan(&f.ID, &f.Name, &f.ContentType, &f.Bytes, &f.Checksum, &f.State, &f.Width, &f.Height, &f.CreatedAt, &f.ExpiresAt, &f.Owner.Scope, &f.Owner.TenantID, &f.Owner.UserID, &f.Lease, &f.Attempts, &r.Kind, &g.ID, &g.ArtifactID, &g.OriginProjectID, &g.TenantID, &g.GrantorUserID, &g.GranteeUserID, &g.CreatedAt, &g.ExpiresAt, &g.RevokedAt)
	return r, classify(e)
}
func (s *ProjectStore) Shared(ctx context.Context, a domain.Actor, p ports.PageRequest) (ports.Page[ports.SharedArtifact], error) {
	out := ports.Page[ports.SharedArtifact]{Items: []ports.SharedArtifact{}}
	if e := s.check(ctx, a); e != nil {
		return out, e
	}
	scope, limit, at, id, e := pageArgs(a, "received-artifacts", p)
	if e != nil {
		return out, e
	}
	rows, e := s.pool.Query(ctx, `SELECT g.id::text,a.kind,g.expires_at,g.created_at,f.id::text,f.content_type,f.size_bytes`+sharedFrom+` AND ($3::timestamptz IS NULL OR (g.created_at,g.id::text)<($3,$4)) ORDER BY g.created_at DESC,g.id DESC LIMIT $5`, a.TenantID, a.UserID, at, id, limit+1)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	positions := []application.PagePosition{}
	for rows.Next() {
		var v ports.SharedArtifact
		var attachment ports.SharedAttachment
		var created time.Time
		if e = rows.Scan(&v.ID, &v.Kind, &v.ExpiresAt, &created, &attachment.ID, &attachment.ContentType, &attachment.Bytes); e != nil {
			return out, e
		}
		v.Attachments = []ports.SharedAttachment{attachment}
		out.Items = append(out.Items, v)
		positions = append(positions, application.PagePosition{CreatedAt: created, ID: v.ID})
	}
	if e = rows.Err(); e != nil {
		return out, e
	}
	return finishPage(out.Items, positions, limit, scope)
}
