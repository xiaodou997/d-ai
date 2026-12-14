package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"xiaodou/dai/internal/ai/core/identity"
	aierrors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace/application"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

type AssetStore struct{ pool *pgxpool.Pool }

func NewAssetStore(pool *pgxpool.Pool) *AssetStore { return &AssetStore{pool: pool} }

var _ ports.AssetStore = (*AssetStore)(nil)

func (s *AssetStore) PrivateEphemeral(ctx context.Context, id string) (bool, error) {
	var found bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM ai_workspace_private_legacy_media WHERE asset_id=$1)`, id).Scan(&found)
	return found, err
}

func assetScope(a domain.Actor) (domain.Ownership, error) {
	scope := identity.ScopeTenant
	if a.Role == domain.RoleCustomer {
		scope = identity.ScopeUser
	}
	return application.CreationOwner(a, domain.KindFile, scope)
}

func (s *AssetStore) actorOwner(ctx context.Context, a domain.Actor) (domain.Ownership, error) {
	o, err := assetScope(a)
	if err != nil {
		return o, err
	}
	var active bool
	err = s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM iam_accounts u JOIN iam_tenants t ON t.tenant_id=u.tenant_id WHERE u.user_id=$1 AND u.tenant_id=$2 AND u.user_type=$3 AND u.status='active' AND u.credential_state='active' AND t.status='active')`, a.UserID, a.TenantID, int(a.Role)).Scan(&active)
	if err != nil {
		return o, err
	}
	if !active {
		return o, aierrors.ErrNotFound
	}
	return o, nil
}
func assetErr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return aierrors.ErrNotFound
	}
	return err
}

const fileColumns = `f.id::text,f.name,f.content_type,f.size_bytes,f.checksum,f.state,f.width,f.height,f.created_at,f.expires_at,f.owner_scope,f.tenant_id,f.owner_key,COALESCE(f.lease_id::text,''),f.attempts`

func scanFile(row pgx.Row) (ports.AssetRecord, error) {
	var r ports.AssetRecord
	err := row.Scan(&r.ID, &r.Name, &r.ContentType, &r.Bytes, &r.Checksum, &r.State, &r.Width, &r.Height, &r.CreatedAt, &r.ExpiresAt, &r.Owner.Scope, &r.Owner.TenantID, &r.Owner.UserID, &r.Lease, &r.Attempts)
	return r, assetErr(err)
}
func (s *AssetStore) File(ctx context.Context, a domain.Actor, id string) (ports.AssetRecord, error) {
	o, e := s.actorOwner(ctx, a)
	if e != nil {
		return ports.AssetRecord{}, e
	}
	if _, e := uuid.Parse(id); e != nil {
		return ports.AssetRecord{}, aierrors.ErrNotFound
	}
	return scanFile(s.pool.QueryRow(ctx, `SELECT `+fileColumns+` FROM ai_workspace_files f WHERE f.id=$1 AND f.owner_scope=$2 AND f.tenant_id=$3 AND f.owner_key=$4 AND f.deleted_at IS NULL AND (f.expires_at IS NULL OR f.expires_at>now())`, id, o.Scope, o.TenantID, o.UserID))
}
func (s *AssetStore) FindReservation(ctx context.Context, a domain.Actor, scope, key, fp string) (ports.AssetRecord, error) {
	o, e := s.actorOwner(ctx, a)
	if e != nil {
		return ports.AssetRecord{}, e
	}
	var id, fingerprint string
	var deleted *time.Time
	err := s.pool.QueryRow(ctx, `SELECT id::text,fingerprint,deleted_at FROM ai_workspace_files WHERE mutation_scope=$1 AND mutation_key=$2 AND owner_scope=$3 AND tenant_id=$4 AND owner_key=$5`, scope, key, o.Scope, o.TenantID, o.UserID).Scan(&id, &fingerprint, &deleted)
	if err != nil {
		return ports.AssetRecord{}, assetErr(err)
	}
	if deleted != nil || fingerprint != fp {
		return ports.AssetRecord{}, aierrors.ErrConflict
	}
	return s.File(ctx, a, id)
}
func (s *AssetStore) Reserve(ctx context.Context, a domain.Actor, in ports.AssetReservation) (ports.AssetRecord, error) {
	o, e := s.actorOwner(ctx, a)
	if e != nil {
		return ports.AssetRecord{}, e
	}
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return ports.AssetRecord{}, e
	}
	defer tx.Rollback(ctx)
	// Serialize reservation with account deletion so its cleanup trigger also
	// catches a file created by an in-flight upload.
	var accountID string
	e = tx.QueryRow(ctx, `SELECT u.user_id FROM iam_accounts u JOIN iam_tenants t ON t.tenant_id=u.tenant_id WHERE u.user_id=$1 AND u.tenant_id=$2 AND u.user_type=$3 AND u.status='active' AND u.credential_state='active' AND t.status='active' FOR SHARE OF u,t`, a.UserID, a.TenantID, int(a.Role)).Scan(&accountID)
	if e != nil {
		return ports.AssetRecord{}, assetErr(e)
	}
	var id string
	e = tx.QueryRow(ctx, `INSERT INTO ai_workspace_files(owner_scope,tenant_id,owner_user_id,name,content_type,size_bytes,checksum,mutation_scope,mutation_key,fingerprint,expires_at) VALUES($1,$2,NULLIF($3,''),$4,$5,$6,$7,$8,$9,$10,$11) ON CONFLICT(mutation_scope,mutation_key) DO NOTHING RETURNING id::text`, o.Scope, o.TenantID, o.UserID, in.Name, in.ContentType, in.Bytes, in.Checksum, in.Scope, in.Key, in.Fingerprint, in.ExpiresAt).Scan(&id)
	if errors.Is(e, pgx.ErrNoRows) {
		_ = tx.Rollback(ctx)
		return s.FindReservation(ctx, a, in.Scope, in.Key, in.Fingerprint)
	}
	if e != nil {
		return ports.AssetRecord{}, e
	}
	if in.Source != nil {
		kind := "image"
		if in.Source.SourceKind == "message" {
			kind = "text"
		}
		_, e = tx.Exec(ctx, `INSERT INTO ai_workspace_artifacts(file_id,owner_scope,tenant_id,owner_key,kind,source_kind,source_id,output_index) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, id, o.Scope, o.TenantID, o.UserID, kind, in.Source.SourceKind, in.Source.SourceID, in.Source.OutputIndex)
		if e != nil {
			return ports.AssetRecord{}, e
		}
	}
	if e = tx.Commit(ctx); e != nil {
		return ports.AssetRecord{}, e
	}
	return s.File(ctx, a, id)
}
func (s *AssetStore) Files(ctx context.Context, a domain.Actor, p ports.PageRequest) (ports.Page[ports.FileView], error) {
	out := ports.Page[ports.FileView]{Items: []ports.FileView{}}
	o, e := s.actorOwner(ctx, a)
	if e != nil {
		return out, e
	}
	scope, _ := application.RequestScope(a, "files")
	limit, c, e := application.NormalizePage(p, scope)
	if e != nil {
		return out, e
	}
	var at *time.Time
	var id string
	if c != nil {
		at = &c.CreatedAt
		id = c.ID
	}
	rows, e := s.pool.Query(ctx, `SELECT `+fileColumns+` FROM ai_workspace_files f WHERE f.owner_scope=$1 AND f.tenant_id=$2 AND f.owner_key=$3 AND f.deleted_at IS NULL AND (f.expires_at IS NULL OR f.expires_at>now()) AND ($4::timestamptz IS NULL OR (f.created_at,f.id)<($4,NULLIF($5,'')::uuid)) ORDER BY f.created_at DESC,f.id DESC LIMIT $6`, o.Scope, o.TenantID, o.UserID, at, id, limit+1)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	for rows.Next() {
		r, e := scanFile(rows)
		if e != nil {
			return out, e
		}
		if len(out.Items) == limit {
			last := out.Items[limit-1]
			out.NextCursor, _ = application.EncodeCursor(scope, application.PagePosition{CreatedAt: last.CreatedAt, ID: last.ID})
			break
		}
		out.Items = append(out.Items, r.FileView)
	}
	return out, rows.Err()
}
func (s *AssetStore) artifact(ctx context.Context, a domain.Actor, id string, byFile bool) (ports.ArtifactView, error) {
	var out ports.ArtifactView
	o, e := s.actorOwner(ctx, a)
	if e != nil {
		return out, e
	}
	if _, e := uuid.Parse(id); e != nil {
		return out, aierrors.ErrNotFound
	}
	var fileID string
	e = s.pool.QueryRow(ctx, `SELECT id::text,file_id::text,kind,source_kind,source_id::text,output_index,created_at FROM ai_workspace_artifacts WHERE (($5::boolean AND file_id=$1) OR (NOT $5::boolean AND id=$1)) AND owner_scope=$2 AND tenant_id=$3 AND owner_key=$4 AND deleted_at IS NULL`, id, o.Scope, o.TenantID, o.UserID, byFile).Scan(&out.ID, &fileID, &out.Kind, &out.SourceKind, &out.SourceID, &out.OutputIndex, &out.CreatedAt)
	if e != nil {
		return out, assetErr(e)
	}
	r, e := s.File(ctx, a, fileID)
	out.File = r.FileView
	return out, e
}
func (s *AssetStore) Artifact(ctx context.Context, a domain.Actor, id string) (ports.ArtifactView, error) {
	return s.artifact(ctx, a, id, false)
}
func (s *AssetStore) ArtifactForFile(ctx context.Context, a domain.Actor, id string) (ports.ArtifactView, error) {
	return s.artifact(ctx, a, id, true)
}
func (s *AssetStore) Artifacts(ctx context.Context, a domain.Actor, p ports.PageRequest) (ports.Page[ports.ArtifactView], error) {
	out := ports.Page[ports.ArtifactView]{Items: []ports.ArtifactView{}}
	o, e := s.actorOwner(ctx, a)
	if e != nil {
		return out, e
	}
	scope, _ := application.RequestScope(a, "artifacts")
	limit, c, e := application.NormalizePage(p, scope)
	if e != nil {
		return out, e
	}
	var at *time.Time
	var id string
	if c != nil {
		at = &c.CreatedAt
		id = c.ID
	}
	rows, e := s.pool.Query(ctx, `SELECT id::text,created_at FROM ai_workspace_artifacts WHERE owner_scope=$1 AND tenant_id=$2 AND owner_key=$3 AND deleted_at IS NULL AND ($4::timestamptz IS NULL OR (created_at,id)<($4,NULLIF($5,'')::uuid)) ORDER BY created_at DESC,id DESC LIMIT $6`, o.Scope, o.TenantID, o.UserID, at, id, limit+1)
	if e != nil {
		return out, e
	}
	var ids []string
	var dates []time.Time
	for rows.Next() {
		var id string
		var at time.Time
		if e = rows.Scan(&id, &at); e != nil {
			rows.Close()
			return out, e
		}
		ids = append(ids, id)
		dates = append(dates, at)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return out, e
	}
	if len(ids) > limit {
		out.NextCursor, _ = application.EncodeCursor(scope, application.PagePosition{CreatedAt: dates[limit-1], ID: ids[limit-1]})
		ids = ids[:limit]
	}
	for _, id := range ids {
		v, e := s.Artifact(ctx, a, id)
		if errors.Is(e, aierrors.ErrNotFound) {
			continue
		}
		if e != nil {
			return out, e
		}
		out.Items = append(out.Items, v)
	}
	return out, nil
}
func (s *AssetStore) DeleteArtifact(ctx context.Context, a domain.Actor, id string) error {
	v, e := s.Artifact(ctx, a, id)
	if e != nil {
		return e
	}
	_, e = s.pool.Exec(ctx, `UPDATE ai_workspace_artifacts SET deleted_at=now() WHERE id=$1 AND deleted_at IS NULL`, v.ID)
	return e
}
func (s *AssetStore) DeleteFile(ctx context.Context, a domain.Actor, id string) error {
	r, e := s.File(ctx, a, id)
	if e != nil {
		return e
	}
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	var locked string
	if e = tx.QueryRow(ctx, `SELECT id::text FROM ai_workspace_files WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, r.ID).Scan(&locked); e != nil {
		return assetErr(e)
	}
	// A separate statement sees links committed while waiting for the file lock.
	tag, e := tx.Exec(ctx, `UPDATE ai_workspace_files f SET deleted_at=now() WHERE id=$1 AND NOT EXISTS(SELECT 1 FROM ai_workspace_artifacts a WHERE a.file_id=f.id) AND NOT EXISTS(SELECT 1 FROM ai_workspace_project_items i WHERE i.file_id=f.id)`, r.ID)
	if e != nil {
		return e
	}
	if tag.RowsAffected() == 0 {
		return aierrors.ErrConflict
	}
	return tx.Commit(ctx)
}

func (s *AssetStore) Source(ctx context.Context, a domain.Actor, in ports.SaveArtifact) (ports.SourceSnapshot, error) {
	out := ports.SourceSnapshot{Kind: in.SourceKind, OutputIndex: in.OutputIndex}
	if in.SourceKind == "image_task" {
		ref := ports.TaskImageRef{TaskID: in.SourceID, Index: in.OutputIndex}
		found, err := s.TaskImageSources(ctx, a, []ports.TaskImageRef{ref}, true)
		if err != nil {
			return out, err
		}
		image, ok := found[ref]
		if !ok {
			return out, aierrors.ErrNotFound
		}
		return image, nil
	}
	o, e := s.actorOwner(ctx, a)
	if e != nil {
		return out, e
	}
	e = s.pool.QueryRow(ctx, `SELECT m.content_text FROM ai_workspace_messages m JOIN ai_workspace_threads t ON t.id=m.thread_id WHERE m.id=$1 AND m.role='assistant' AND t.owner_scope=$2 AND t.tenant_id=$3 AND t.user_id=$4 AND t.status='active' AND (NOT t.assistant_bound OR EXISTS(SELECT 1 FROM ai_workspace_assistant_runs r WHERE r.assistant_message_id=m.id AND r.status='completed')) AND COALESCE(m.error_json->>'stream_status','completed') IN ('completed','done')`, in.SourceID, o.Scope, o.TenantID, o.UserID).Scan(&out.Text)
	return out, assetErr(e)
}

// Select only the requested outputs. Polling inline images needs the content
// version, but never transfers their Base64 from PostgreSQL to the gateway.
func (s *AssetStore) TaskImageSources(ctx context.Context, a domain.Actor, refs []ports.TaskImageRef, includeBytes bool) (map[ports.TaskImageRef]ports.SourceSnapshot, error) {
	o, err := s.actorOwner(ctx, a)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(refs))
	indices := make([]int32, len(refs))
	for i, r := range refs {
		ids[i] = r.TaskID
		indices[i] = int32(r.Index)
	}
	rows, err := s.pool.Query(ctx, `SELECT want.ord, COALESCE(t.expires_at,t.created_at+interval '24 hours'),
		COALESCE(CASE WHEN asset IS NOT NULL THEN asset->>'id' ELSE datum->>'asset_ref' END,''),
		COALESCE(CASE WHEN asset IS NOT NULL THEN COALESCE(NULLIF(asset->>'original_url',''),asset->>'display_url') ELSE datum->>'url' END,''),
		CASE WHEN $5 THEN inline ELSE '' END,
		CASE WHEN inline<>'' THEN encode(sha256(convert_to(inline,'UTF8')),'hex') ELSE '' END
	FROM unnest($1::uuid[], $2::int[]) WITH ORDINALITY AS want(id,idx,ord)
	JOIN ai_async_tasks t ON t.id=want.id
	CROSS JOIN LATERAL (SELECT t.result_payload->'assets'->want.idx AS asset,t.result_payload->'data'->want.idx AS datum) item
	CROSS JOIN LATERAL (SELECT CASE WHEN asset IS NULL THEN COALESCE(datum->>'b64_json','') ELSE '' END AS inline) b
	WHERE want.idx>=0 AND t.tenant_id=$3 AND COALESCE(t.user_id,'')=$4
	AND t.task_type IN ('console.images.generation','console.images.edit') AND t.status='completed'
	AND COALESCE(t.expires_at,t.created_at+interval '24 hours')>now() AND (asset IS NOT NULL OR datum IS NOT NULL)`, ids, indices, o.TenantID, o.UserID, includeBytes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[ports.TaskImageRef]ports.SourceSnapshot, len(refs))
	for rows.Next() {
		var position int
		var v ports.SourceSnapshot
		if err := rows.Scan(&position, &v.ExpiresAt, &v.Ref, &v.URL, &v.Base64, &v.InlineVersion); err != nil {
			return nil, err
		}
		ref := refs[position-1]
		v.Kind, v.TaskID, v.OutputIndex = "image_task", ref.TaskID, ref.Index
		out[ref] = v
	}
	return out, rows.Err()
}

func (s *AssetStore) Uploaded(ctx context.Context, id string) error {
	tag, e := s.pool.Exec(ctx, `UPDATE ai_workspace_files SET state='pending',attempts=0,available_at=now() WHERE id=$1 AND state IN ('uploading','failed') AND deleted_at IS NULL`, id)
	if e != nil {
		return e
	}
	if tag.RowsAffected() == 0 {
		var ready bool
		if err := s.pool.QueryRow(ctx, `SELECT state IN ('pending','processing','ready') AND deleted_at IS NULL FROM ai_workspace_files WHERE id=$1`, id).Scan(&ready); err == nil && ready {
			return nil
		}
		return aierrors.ErrConflict
	}
	return nil
}
func (s *AssetStore) Claim(ctx context.Context) (ports.AssetRecord, error) {
	return scanFile(s.pool.QueryRow(ctx, `UPDATE ai_workspace_files f SET state='processing',lease_id=gen_random_uuid(),lease_until=now()+interval '2 minutes',attempts=attempts+1 WHERE id=(SELECT id FROM ai_workspace_files WHERE deleted_at IS NULL AND (expires_at IS NULL OR expires_at>now()) AND available_at<=now() AND ((state='pending') OR (state='uploading' AND created_at<now()-interval '1 minute') OR (state='processing' AND lease_until<now())) ORDER BY created_at FOR UPDATE SKIP LOCKED LIMIT 1) RETURNING f.id::text,f.name,f.content_type,f.size_bytes,f.checksum,f.state,f.width,f.height,f.created_at,f.expires_at,f.owner_scope,f.tenant_id,f.owner_key,COALESCE(f.lease_id::text,''),f.attempts`))
}
func (s *AssetStore) Complete(ctx context.Context, r ports.AssetRecord, w, h int) error {
	tag, e := s.pool.Exec(ctx, `UPDATE ai_workspace_files SET state='ready',width=$3,height=$4,lease_id=NULL,lease_until=NULL WHERE id=$1 AND lease_id=$2 AND lease_until>now() AND deleted_at IS NULL AND (expires_at IS NULL OR expires_at>now())`, r.ID, r.Lease, w, h)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return aierrors.ErrConflict
	}
	return nil
}
func (s *AssetStore) Retry(ctx context.Context, r ports.AssetRecord) error {
	_, e := s.pool.Exec(ctx, `UPDATE ai_workspace_files SET state=CASE WHEN attempts>=5 THEN 'failed' ELSE 'pending' END,available_at=now()+interval '10 seconds',lease_id=NULL,lease_until=NULL WHERE id=$1 AND lease_id=$2`, r.ID, r.Lease)
	return e
}
func (s *AssetStore) Purge(ctx context.Context) error {
	if _, e := s.pool.Exec(ctx, `DELETE FROM ai_workspace_diagnostic_payloads WHERE request_id IN(SELECT p.request_id FROM ai_workspace_diagnostic_payloads p WHERE p.created_at<clock_timestamp()-interval '1 hour' OR NOT EXISTS(SELECT 1 FROM ai_workspace_diagnostic_captures c JOIN ai_workspace_diagnostic_grants g ON g.id=c.grant_id WHERE c.request_id=p.request_id AND ai_workspace_diagnostic_active(g)) ORDER BY p.created_at LIMIT 100 FOR UPDATE OF p SKIP LOCKED)`); e != nil {
		return e
	}
	if _, e := s.pool.Exec(ctx, `DELETE FROM ai_workspace_content_access_events WHERE id IN(SELECT id FROM ai_workspace_content_access_events WHERE created_at<now()-interval '90 days' ORDER BY created_at LIMIT 100 FOR UPDATE SKIP LOCKED)`); e != nil {
		return e
	}
	if _, e := s.pool.Exec(ctx, `DELETE FROM ai_workspace_diagnostic_grants WHERE id IN(SELECT id FROM ai_workspace_diagnostic_grants WHERE expires_at<now()-interval '90 days' ORDER BY expires_at LIMIT 100 FOR UPDATE SKIP LOCKED)`); e != nil {
		return e
	}

	// Project purge removes only its references and grants, never independent bytes.
	if _, e := s.pool.Exec(ctx, `DELETE FROM ai_workspace_projects WHERE id IN(SELECT id FROM ai_workspace_projects WHERE deleted_at<now()-interval '30 days' ORDER BY deleted_at LIMIT 100 FOR UPDATE SKIP LOCKED)`); e != nil {
		return e
	}
	if _, e := s.pool.Exec(ctx, `DELETE FROM ai_workspace_content_mutations WHERE (scope,key) IN(SELECT scope,key FROM ai_workspace_content_mutations WHERE created_at<now()-interval '30 days' ORDER BY created_at LIMIT 100 FOR UPDATE SKIP LOCKED)`); e != nil {
		return e
	}

	_, e := s.pool.Exec(ctx, `WITH candidates AS MATERIALIZED (SELECT a.id FROM ai_workspace_artifacts a JOIN ai_workspace_files f ON f.id=a.file_id WHERE a.deleted_at<now()-interval '30 days' ORDER BY a.deleted_at LIMIT 100 FOR UPDATE OF f SKIP LOCKED), gone AS (DELETE FROM ai_workspace_artifacts WHERE id IN(SELECT id FROM candidates) RETURNING file_id,deleted_at) UPDATE ai_workspace_files f SET deleted_at=COALESCE(f.deleted_at,gone.deleted_at) FROM gone WHERE f.id=gone.file_id AND NOT EXISTS(SELECT 1 FROM ai_workspace_project_items i WHERE i.file_id=f.id)`)
	if e != nil {
		return e
	}
	_, e = s.pool.Exec(ctx, `DELETE FROM ai_workspace_files WHERE id IN(SELECT f.id FROM ai_workspace_files f WHERE (lease_until IS NULL OR lease_until<now()) AND (expires_at<=now() OR (deleted_at<now()-interval '30 days' AND NOT EXISTS(SELECT 1 FROM ai_workspace_artifacts a WHERE a.file_id=f.id) AND NOT EXISTS(SELECT 1 FROM ai_workspace_project_items i WHERE i.file_id=f.id)) OR (state IN ('failed','uploading') AND created_at<now()-interval '1 day')) ORDER BY created_at LIMIT 100 FOR UPDATE SKIP LOCKED)`)
	return e
}
func (s *AssetStore) Garbage(ctx context.Context) (string, string, error) {
	var id, lease string
	e := s.pool.QueryRow(ctx, `UPDATE ai_workspace_file_garbage SET lease_id=gen_random_uuid(),lease_until=now()+interval '2 minutes' WHERE file_id=(SELECT file_id FROM ai_workspace_file_garbage WHERE available_at<=now() AND (lease_until IS NULL OR lease_until<now()) FOR UPDATE SKIP LOCKED LIMIT 1) RETURNING file_id::text,lease_id::text`).Scan(&id, &lease)
	return id, lease, assetErr(e)
}
func (s *AssetStore) ForgetGarbage(ctx context.Context, id, lease string) error {
	_, e := s.pool.Exec(ctx, `DELETE FROM ai_workspace_file_garbage WHERE file_id=$1 AND lease_id=$2 AND lease_until>now()`, id, lease)
	return e
}
