package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	aierrors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

type AssistantStore struct{ pool *pgxpool.Pool }

func NewAssistantStore(pool *pgxpool.Pool) *AssistantStore { return &AssistantStore{pool: pool} }

var _ ports.AssistantStore = (*AssistantStore)(nil)

func (s *AssistantStore) Transact(ctx context.Context, fn func(ports.AssistantTx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if err := fn(&assistantTx{tx: tx}); err != nil {
		return classify(err)
	}
	return classify(tx.Commit(ctx))
}

type assistantTx struct{ tx pgx.Tx }

func (t *assistantTx) LockMutation(ctx context.Context, identity ports.MutationIdentity) (*ports.StoredMutation, error) {
	if _, err := t.tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, identity.Scope+":"+identity.Key); err != nil {
		return nil, err
	}
	r := &ports.StoredMutation{Identity: identity}
	err := t.tx.QueryRow(ctx, `SELECT fingerprint,resource_id::text,result FROM ai_workspace_mutations WHERE scope=$1 AND request_key=$2`, identity.Scope, identity.Key).Scan(&r.Identity.Fingerprint, &r.ResourceID, &r.Result)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return r, err
}

func (t *assistantTx) RecordMutation(ctx context.Context, actor domain.Actor, r ports.StoredMutation) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO ai_workspace_mutations(scope,request_key,fingerprint,actor_user_id,tenant_id,resource_id,result) VALUES($1,$2,$3,$4,NULLIF($5,''),$6,$7)`, r.Identity.Scope, r.Identity.Key, r.Identity.Fingerprint, actor.UserID, actor.TenantID, r.ResourceID, r.Result)
	return err
}

const assistantSelect = `SELECT a.id::text,a.owner_scope,COALESCE(a.tenant_id,''),COALESCE(a.owner_user_id,''),a.lifecycle,a.audience,a.allow_copy,a.revision,
 COALESCE(a.current_version_id::text,''),a.published_draft_revision,a.created_at,a.created_by,a.updated_by,
 d.revision,d.definition,COALESCE(v.version_no,0),COALESCE(v.definition,'{}'::jsonb),v.revoked_at
 FROM ai_assistants a JOIN ai_assistant_drafts d ON d.assistant_id=a.id LEFT JOIN ai_assistant_versions v ON v.id=a.current_version_id`

func scanAssistant(row pgx.Row) (ports.AssistantRecord, error) {
	var r ports.AssistantRecord
	var draft, published []byte
	a := &r.Assistant
	a.Kind = domain.KindAssistant
	err := row.Scan(&a.ID, &a.Owner.Scope, &a.Owner.TenantID, &a.Owner.UserID, &a.State, &a.Audience, &a.AllowCopy, &a.Revision, &a.CurrentVersionID, &r.PublishedDraftRevision, &r.CreatedAt, &r.CreatedBy, &r.UpdatedBy, &r.DraftRevision, &draft, &r.Version.Number, &published, &r.Version.RevokedAt)
	if err != nil {
		return r, err
	}
	r.Version.ID = a.CurrentVersionID
	r.Version.AssistantID = a.ID
	if err := json.Unmarshal(draft, &r.Draft); err != nil {
		return r, err
	}
	err = json.Unmarshal(published, &r.Published)
	return r, err
}

func (t *assistantTx) Get(ctx context.Context, id string, lock bool) (ports.AssistantRecord, error) {
	if lock {
		var locked string
		if err := t.tx.QueryRow(ctx, `SELECT id::text FROM ai_assistants WHERE id=$1 FOR UPDATE`, id).Scan(&locked); err != nil {
			return ports.AssistantRecord{}, err
		}
	}
	return scanAssistant(t.tx.QueryRow(ctx, assistantSelect+` WHERE a.id=$1`, id))
}

func (t *assistantTx) ListOwned(ctx context.Context, owner domain.Ownership, position *ports.AssistantPosition, limit int, includeArchived bool) ([]ports.AssistantRecord, error) {
	var at *time.Time
	var id *string
	if position != nil {
		at = &position.CreatedAt
		id = &position.ID
	}
	rows, err := t.tx.Query(ctx, assistantSelect+` WHERE a.owner_scope=$1 AND COALESCE(a.tenant_id,'')=$2 AND COALESCE(a.owner_user_id,'')=$3
 AND ($7 OR a.lifecycle <> 'archived') AND ($5::timestamptz IS NULL OR (a.created_at,a.id)<($5::timestamptz,$6::uuid)) ORDER BY a.created_at DESC,a.id DESC LIMIT $4`, owner.Scope, owner.TenantID, owner.UserID, limit, at, id, includeArchived)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []ports.AssistantRecord{}
	for rows.Next() {
		r, err := scanAssistant(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, r)
	}
	return items, rows.Err()
}

func (t *assistantTx) Insert(ctx context.Context, r ports.AssistantRecord) error {
	a := r.Assistant
	_, err := t.tx.Exec(ctx, `INSERT INTO ai_assistants(id,owner_scope,tenant_id,owner_user_id,audience,created_by,updated_by,created_at) VALUES($1,$2,NULLIF($3,''),NULLIF($4,''),$5,$6,$7,$8)`, a.ID, a.Owner.Scope, a.Owner.TenantID, a.Owner.UserID, a.Audience, r.CreatedBy, r.UpdatedBy, r.CreatedAt)
	if err != nil {
		return err
	}
	definition, err := json.Marshal(r.Draft)
	if err != nil {
		return err
	}
	_, err = t.tx.Exec(ctx, `INSERT INTO ai_assistant_drafts(assistant_id,revision,definition) VALUES($1,$2,$3)`, a.ID, r.DraftRevision, definition)
	return err
}

func (t *assistantTx) Update(ctx context.Context, r ports.AssistantRecord) error {
	a := r.Assistant
	_, err := t.tx.Exec(ctx, `UPDATE ai_assistants SET lifecycle=$2,allow_copy=$3,revision=$4,current_version_id=NULLIF($5,'')::uuid,published_draft_revision=$6,updated_by=$7,updated_at=now(),audience=$8 WHERE id=$1`, a.ID, a.State, a.AllowCopy, a.Revision, a.CurrentVersionID, r.PublishedDraftRevision, r.UpdatedBy, a.Audience)
	if err != nil {
		return err
	}
	definition, err := json.Marshal(r.Draft)
	if err != nil {
		return err
	}
	_, err = t.tx.Exec(ctx, `UPDATE ai_assistant_drafts SET revision=$2,definition=$3 WHERE assistant_id=$1`, a.ID, r.DraftRevision, definition)
	return err
}

func (t *assistantTx) InsertVersion(ctx context.Context, assistantID string, v ports.AssistantVersionView, actorID string) error {
	definition, err := json.Marshal(v.Definition)
	if err != nil {
		return err
	}
	_, err = t.tx.Exec(ctx, `INSERT INTO ai_assistant_versions(id,assistant_id,version_no,draft_revision,definition,change_note,created_by,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, v.ID, assistantID, v.Number, v.DraftRevision, definition, v.ChangeNote, actorID, v.CreatedAt)
	return err
}

func (t *assistantTx) Versions(ctx context.Context, assistantID string, position *ports.AssistantPosition, limit int) ([]ports.AssistantVersionView, error) {
	var at *time.Time
	var id *string
	if position != nil {
		at = &position.CreatedAt
		id = &position.ID
	}
	rows, err := t.tx.Query(ctx, `SELECT id::text,version_no,draft_revision,definition,change_note,created_at FROM ai_assistant_versions
 WHERE assistant_id=$1 AND ($3::timestamptz IS NULL OR (created_at,id)<($3::timestamptz,$4::uuid)) ORDER BY created_at DESC,id DESC LIMIT $2`, assistantID, limit, at, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []ports.AssistantVersionView{}
	for rows.Next() {
		var v ports.AssistantVersionView
		var definition []byte
		if err := rows.Scan(&v.ID, &v.Number, &v.DraftRevision, &definition, &v.ChangeNote, &v.CreatedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(definition, &v.Definition); err != nil {
			return nil, err
		}
		items = append(items, v)
	}
	return items, rows.Err()
}

func classify(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return aierrors.ErrNotFound
	}
	var pgerr *pgconn.PgError
	if errors.As(err, &pgerr) {
		switch pgerr.Code {
		case "23505":
			return aierrors.ErrConflict
		case "23503":
			return aierrors.ErrNotFound
		case "23514", "22P02":
			return aierrors.ErrInvalidFieldValue
		}
	}
	return err
}
