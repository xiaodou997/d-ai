package postgres

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
	"xiaodou/dai/internal/ai/core/identity"
	aierrors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

func (t *assistantTx) DistributionTenants(ctx context.Context, id string) ([]string, error) {
	rows, err := t.tx.Query(ctx, `SELECT tenant_id FROM ai_assistant_tenant_grants WHERE assistant_id=$1 ORDER BY tenant_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (t *assistantTx) ReplaceDistribution(ctx context.Context, id string, input ports.DistributionInput) error {
	var count int
	if err := t.tx.QueryRow(ctx, `SELECT count(*) FROM iam_tenants WHERE tenant_id=ANY($1::text[]) AND status NOT IN ('deleting','purging')`, input.TenantIDs).Scan(&count); err != nil {
		return err
	}
	if count != len(input.TenantIDs) {
		return aierrors.NewValidationError("tenant_ids", "unknown or deleting tenant")
	}
	if _, err := t.tx.Exec(ctx, `DELETE FROM ai_assistant_tenant_grants WHERE assistant_id=$1`, id); err != nil {
		return err
	}
	if _, err := t.tx.Exec(ctx, `INSERT INTO ai_assistant_tenant_grants(assistant_id,tenant_id) SELECT $1,unnest($2::text[])`, id, input.TenantIDs); err != nil {
		return err
	}
	// Removing distribution also removes earlier consent. Regranting later
	// cannot silently turn a tenant's assistant back on.
	if input.Audience == domain.AudienceSelectedTenants {
		_, err := t.tx.Exec(ctx, `UPDATE ai_assistant_tenant_settings SET enabled=false,revision=revision+1 WHERE assistant_id=$1 AND enabled AND NOT(tenant_id=ANY($2::text[]))`, id, input.TenantIDs)
		return err
	}
	return nil
}

func (t *assistantTx) OfficialAccess(ctx context.Context, id, tenant string) (ports.OfficialSetting, bool, error) {
	s := ports.OfficialSetting{AssistantID: id, TenantID: tenant}
	var granted bool
	err := t.tx.QueryRow(ctx, `SELECT COALESCE(s.revision,0),COALESCE(s.enabled,false),COALESCE(s.accepted_version_id::text,''),
 EXISTS(SELECT 1 FROM ai_assistant_tenant_grants g WHERE g.assistant_id=$1 AND g.tenant_id=$2)
 FROM (SELECT 1) x LEFT JOIN ai_assistant_tenant_settings s ON s.assistant_id=$1 AND s.tenant_id=$2`, id, tenant).Scan(&s.Revision, &s.Enabled, &s.AcceptedVersionID, &granted)
	return s, granted, err
}
func (t *assistantTx) SaveOfficialSetting(ctx context.Context, s ports.OfficialSetting) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO ai_assistant_tenant_settings(assistant_id,tenant_id,enabled,accepted_version_id,revision) VALUES($1,$2,$3,NULLIF($4,'')::uuid,$5)
 ON CONFLICT(assistant_id,tenant_id) DO UPDATE SET enabled=excluded.enabled,accepted_version_id=excluded.accepted_version_id,revision=excluded.revision`, s.AssistantID, s.TenantID, s.Enabled, s.AcceptedVersionID, s.Revision)
	return err
}
func (t *assistantTx) Version(ctx context.Context, assistantID, versionID string) (domain.AssistantVersion, ports.AssistantDefinition, error) {
	v := domain.AssistantVersion{AssistantID: assistantID, ID: versionID}
	var d ports.AssistantDefinition
	var raw []byte
	err := t.tx.QueryRow(ctx, `SELECT version_no,definition,revoked_at FROM ai_assistant_versions WHERE assistant_id=$1 AND id=$2`, assistantID, versionID).Scan(&v.Number, &raw, &v.RevokedAt)
	if err != nil {
		return v, d, err
	}
	err = json.Unmarshal(raw, &d)
	return v, d, err
}
func (t *assistantTx) RevokeVersion(ctx context.Context, assistantID, versionID string) error {
	_, err := t.tx.Exec(ctx, `UPDATE ai_assistant_versions SET revoked_at=now() WHERE assistant_id=$1 AND id=$2 AND revoked_at IS NULL`, assistantID, versionID)
	return err
}

func (t *assistantTx) ListOfficial(ctx context.Context, tenant string, position *ports.AssistantPosition, limit int) ([]ports.OfficialRecord, error) {
	var at *time.Time
	var after *string
	if position != nil {
		at = &position.CreatedAt
		after = &position.ID
	}
	rows, err := t.tx.Query(ctx, `SELECT a.id::text,a.lifecycle,a.audience,a.allow_copy,a.current_version_id::text,a.created_at,v.version_no,v.definition,v.revoked_at,
 COALESCE(s.revision,0),COALESCE(s.enabled,false),COALESCE(s.accepted_version_id::text,''),COALESCE(accepted.version_no,0),accepted.revoked_at,
 EXISTS(SELECT 1 FROM ai_assistant_tenant_grants g WHERE g.assistant_id=a.id AND g.tenant_id=$1)
 FROM ai_assistants a JOIN ai_assistant_versions v ON v.id=a.current_version_id
 LEFT JOIN ai_assistant_tenant_settings s ON s.assistant_id=a.id AND s.tenant_id=$1
 LEFT JOIN ai_assistant_versions accepted ON accepted.assistant_id=a.id AND accepted.id=s.accepted_version_id
 WHERE a.owner_scope='platform' AND (a.lifecycle<>'archived' OR s.assistant_id IS NOT NULL)
 AND (a.audience='all_tenants' OR EXISTS(SELECT 1 FROM ai_assistant_tenant_grants g WHERE g.assistant_id=a.id AND g.tenant_id=$1))
 AND ($3::timestamptz IS NULL OR (a.created_at,a.id)<($3::timestamptz,$4::uuid)) ORDER BY a.created_at DESC,a.id DESC LIMIT $2`, tenant, limit, at, after)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []ports.OfficialRecord{}
	for rows.Next() {
		var r ports.OfficialRecord
		var raw []byte
		a := &r.Record.Assistant
		a.Kind = domain.KindAssistant
		a.Owner.Scope = identity.ScopePlatform
		if err := rows.Scan(&a.ID, &a.State, &a.Audience, &a.AllowCopy, &a.CurrentVersionID, &r.Record.CreatedAt, &r.Record.Version.Number, &raw, &r.Record.Version.RevokedAt, &r.Setting.Revision, &r.Setting.Enabled, &r.Setting.AcceptedVersionID, &r.Accepted.Number, &r.Accepted.RevokedAt, &r.Granted); err != nil {
			return nil, err
		}
		r.Record.Version.ID = a.CurrentVersionID
		r.Record.Version.AssistantID = a.ID
		r.Setting.AssistantID = a.ID
		r.Setting.TenantID = tenant
		r.Accepted.ID = r.Setting.AcceptedVersionID
		r.Accepted.AssistantID = a.ID
		if err := json.Unmarshal(raw, &r.Record.Published); err != nil {
			return nil, err
		}
		items = append(items, r)
	}
	return items, rows.Err()
}

func (t *assistantTx) ListCatalog(ctx context.Context, actor domain.Actor, position *ports.AssistantPosition, limit int) ([]ports.CatalogRecord, error) {
	var at *time.Time
	var after *string
	if position != nil {
		at = &position.CreatedAt
		after = &position.ID
	}
	rows, err := t.tx.Query(ctx, `SELECT a.id::text,a.owner_scope,COALESCE(a.tenant_id,''),COALESCE(a.owner_user_id,''),a.lifecycle,a.audience,a.allow_copy,a.current_version_id::text,a.created_at,
 v.id::text,v.version_no,v.definition,COALESCE(s.enabled,false),COALESCE(s.accepted_version_id::text,''),
 EXISTS(SELECT 1 FROM ai_assistant_tenant_grants g WHERE g.assistant_id=a.id AND g.tenant_id=$1)
 FROM ai_assistants a LEFT JOIN ai_assistant_tenant_settings s ON s.assistant_id=a.id AND s.tenant_id=$1
 JOIN ai_assistant_versions v ON v.assistant_id=a.id AND v.id=CASE WHEN a.owner_scope='platform' THEN s.accepted_version_id ELSE a.current_version_id END
 WHERE a.lifecycle='active' AND v.revoked_at IS NULL AND (
 (a.owner_scope='user' AND $3 AND a.tenant_id=$1 AND a.owner_user_id=$2) OR
 (a.owner_scope='tenant' AND a.tenant_id=$1) OR
 (a.owner_scope='platform' AND s.enabled AND (a.audience='all_tenants' OR EXISTS(SELECT 1 FROM ai_assistant_tenant_grants g WHERE g.assistant_id=a.id AND g.tenant_id=$1))))
 AND ($5::timestamptz IS NULL OR (a.created_at,a.id)<($5::timestamptz,$6::uuid)) ORDER BY a.created_at DESC,a.id DESC LIMIT $4`, actor.TenantID, actor.UserID, actor.Role == domain.RoleCustomer, limit, at, after)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []ports.CatalogRecord{}
	for rows.Next() {
		var r ports.CatalogRecord
		var raw []byte
		a := &r.Assistant
		a.Kind = domain.KindAssistant
		if err := rows.Scan(&a.ID, &a.Owner.Scope, &a.Owner.TenantID, &a.Owner.UserID, &a.State, &a.Audience, &a.AllowCopy, &a.CurrentVersionID, &r.CreatedAt, &r.Version.ID, &r.Version.Number, &raw, &r.Access.Enabled, &r.Access.AcceptedVersionID, &r.Access.Granted); err != nil {
			return nil, err
		}
		r.Version.AssistantID = a.ID
		r.Access.AssistantID = a.ID
		r.Access.TenantID = actor.TenantID
		if err := json.Unmarshal(raw, &r.Definition); err != nil {
			return nil, err
		}
		items = append(items, r)
	}
	return items, rows.Err()
}

const submissionSelect = `SELECT id::text,source_assistant_id::text,tenant_id,submitter_id,source_revision,definition_snapshot,status,revision,COALESCE(reviewer_id,''),review_note,COALESCE(resulting_assistant_id::text,''),created_at FROM ai_assistant_submissions`

func scanSubmission(row pgx.Row) (ports.SubmissionRecord, error) {
	var s ports.SubmissionRecord
	var raw []byte
	err := row.Scan(&s.ID, &s.SourceAssistantID, &s.TenantID, &s.SubmitterID, &s.SourceRevision, &raw, &s.State, &s.Revision, &s.ReviewerID, &s.ReviewNote, &s.ResultingAssistantID, &s.CreatedAt)
	if err != nil {
		return s, err
	}
	err = json.Unmarshal(raw, &s.Definition)
	return s, err
}
func (t *assistantTx) InsertSubmission(ctx context.Context, s ports.SubmissionRecord) error {
	raw, err := json.Marshal(s.Definition)
	if err != nil {
		return err
	}
	_, err = t.tx.Exec(ctx, `INSERT INTO ai_assistant_submissions(id,source_assistant_id,tenant_id,submitter_id,source_revision,definition_snapshot,created_at) VALUES($1,$2,$3,$4,$5,$6,$7)`, s.ID, s.SourceAssistantID, s.TenantID, s.SubmitterID, s.SourceRevision, raw, s.CreatedAt)
	return err
}
func (t *assistantTx) GetSubmission(ctx context.Context, id string, lock bool) (ports.SubmissionRecord, error) {
	query := submissionSelect + ` WHERE id=$1`
	if lock {
		query += ` FOR UPDATE`
	}
	return scanSubmission(t.tx.QueryRow(ctx, query, id))
}
func (t *assistantTx) UpdateSubmission(ctx context.Context, s ports.SubmissionRecord) error {
	_, err := t.tx.Exec(ctx, `UPDATE ai_assistant_submissions SET status=$2,revision=$3,reviewer_id=NULLIF($4,''),review_note=$5,resulting_assistant_id=NULLIF($6,'')::uuid WHERE id=$1`, s.ID, s.State, s.Revision, s.ReviewerID, s.ReviewNote, s.ResultingAssistantID)
	return err
}
func (t *assistantTx) ListSubmissions(ctx context.Context, actor domain.Actor, state ports.SubmissionState, position *ports.AssistantPosition, limit int) ([]ports.SubmissionRecord, error) {
	var at *time.Time
	var after *string
	if position != nil {
		at = &position.CreatedAt
		after = &position.ID
	}
	rows, err := t.tx.Query(ctx, submissionSelect+` WHERE tenant_id=$1 AND (($3=4 AND submitter_id=$2) OR ($3=3 AND status<>'withdrawn'))
 AND ($4='' OR status=$4) AND ($6::timestamptz IS NULL OR (created_at,id)<($6::timestamptz,$7::uuid)) ORDER BY created_at DESC,id DESC LIMIT $5`, actor.TenantID, actor.UserID, int(actor.Role), string(state), limit, at, after)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []ports.SubmissionRecord{}
	for rows.Next() {
		s, err := scanSubmission(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, s)
	}
	return items, rows.Err()
}
