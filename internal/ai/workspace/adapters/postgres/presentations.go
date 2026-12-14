package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	aierrors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace/application"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

type PresentationStore struct {
	pool   *pgxpool.Pool
	actors *ProjectStore
}

func NewPresentationStore(p *pgxpool.Pool) *PresentationStore {
	return &PresentationStore{p, NewProjectStore(p)}
}

const presentationColumns = `id::text,title,revision,pages,style_id,created_at,updated_at`

func scanPresentation(row pgx.Row) (v ports.PresentationSummary, e error) {
	e = classify(row.Scan(&v.ID, &v.Title, &v.Revision, &v.Pages, &v.StyleID, &v.CreatedAt, &v.UpdatedAt))
	return
}
func (s *PresentationStore) Presentations(ctx context.Context, a domain.Actor, p ports.PageRequest) (ports.Page[ports.PresentationSummary], error) {
	out := ports.Page[ports.PresentationSummary]{Items: []ports.PresentationSummary{}}
	if e := s.actors.check(ctx, a); e != nil {
		return out, e
	}
	scope, limit, at, id, e := pageArgs(a, "presentations", p)
	if e != nil {
		return out, e
	}
	rows, e := s.pool.Query(ctx, `SELECT `+presentationColumns+` FROM ai_workspace_presentations WHERE tenant_id=$1 AND user_id=$2 AND ($3::timestamptz IS NULL OR (created_at,id::text)<($3,$4)) ORDER BY created_at DESC,id DESC LIMIT $5`, a.TenantID, a.UserID, at, id, limit+1)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	positions := []application.PagePosition{}
	for rows.Next() {
		v, e := scanPresentation(rows)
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
func (s *PresentationStore) Presentation(ctx context.Context, a domain.Actor, id string, rev int64) (v ports.Presentation, e error) {
	if e = s.actors.check(ctx, a); e != nil {
		return
	}
	query := `SELECT ` + presentationColumns + `,document FROM ai_workspace_presentations WHERE id=$1 AND tenant_id=$2 AND user_id=$3`
	args := []any{id, a.TenantID, a.UserID}
	if rev > 0 {
		query = `SELECT presentation_id::text,title,revision,pages,style_id,created_at,created_at,document FROM ai_workspace_presentation_versions WHERE presentation_id=$1 AND tenant_id=$2 AND user_id=$3 AND revision=$4`
		args = append(args, rev)
	}
	e = classify(s.pool.QueryRow(ctx, query, args...).Scan(&v.ID, &v.Title, &v.Revision, &v.Pages, &v.StyleID, &v.CreatedAt, &v.UpdatedAt, &v.Document))
	return
}
func (s *PresentationStore) PresentationVersions(ctx context.Context, a domain.Actor, id string) (out []ports.PresentationSummary, e error) {
	if _, e = s.Presentation(ctx, a, id, 0); e != nil {
		return
	}
	out = []ports.PresentationSummary{}
	rows, e := s.pool.Query(ctx, `SELECT presentation_id::text,title,revision,pages,style_id,created_at,created_at FROM ai_workspace_presentation_versions WHERE presentation_id=$1 AND tenant_id=$2 AND user_id=$3 ORDER BY revision DESC LIMIT 20`, id, a.TenantID, a.UserID)
	if e != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		v, err := scanPresentation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s *PresentationStore) SavePresentation(ctx context.Context, a domain.Actor, c ports.PresentationCommand, key ports.MutationIdentity) (out ports.PresentationSummary, e error) {
	if e = s.actors.check(ctx, a); e != nil {
		return
	}
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return
	}
	defer tx.Rollback(ctx)
	var actorID string
	e = tx.QueryRow(ctx, `SELECT u.user_id FROM iam_accounts u JOIN iam_tenants t ON t.tenant_id=u.tenant_id WHERE u.user_id=$1 AND u.tenant_id=$2 AND u.user_type=4 AND u.status='active' AND u.credential_state='active' AND t.status='active' FOR SHARE OF u,t`, a.UserID, a.TenantID).Scan(&actorID)
	if e != nil {
		return out, classify(e)
	}
	if _, e = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, key.Scope+":"+key.Key); e != nil {
		return
	}
	var fp string
	var raw []byte
	e = tx.QueryRow(ctx, `SELECT fingerprint,result FROM ai_workspace_presentation_mutations WHERE scope=$1 AND key=$2 AND tenant_id=$3 AND user_id=$4`, key.Scope, key.Key, a.TenantID, a.UserID).Scan(&fp, &raw)
	if e == nil {
		if fp != key.Fingerprint {
			return out, aierrors.ErrConflict
		}
		e = json.Unmarshal(raw, &out)
		return
	}
	if !errors.Is(e, pgx.ErrNoRows) {
		return
	}
	if c.ID == "" {
		out, e = scanPresentation(tx.QueryRow(ctx, `INSERT INTO ai_workspace_presentations(tenant_id,user_id,title,pages,style_id,document) VALUES($1,$2,$3,$4,$5,$6) RETURNING `+presentationColumns, a.TenantID, a.UserID, c.Title, c.Pages, c.StyleID, c.Document))
	} else {
		out, e = scanPresentation(tx.QueryRow(ctx, `SELECT `+presentationColumns+` FROM ai_workspace_presentations WHERE id=$1 AND tenant_id=$2 AND user_id=$3 FOR UPDATE`, c.ID, a.TenantID, a.UserID))
		if e != nil {
			return
		}
		if e = application.CheckRevision(c.ExpectedRevision, out.Revision); e != nil {
			return
		}
		out, e = scanPresentation(tx.QueryRow(ctx, `UPDATE ai_workspace_presentations SET title=$2,pages=$3,style_id=$4,document=$5,revision=revision+1,updated_at=now() WHERE id=$1 RETURNING `+presentationColumns, c.ID, c.Title, c.Pages, c.StyleID, c.Document))
	}
	if e != nil {
		return
	}
	_, e = tx.Exec(ctx, `INSERT INTO ai_workspace_presentation_versions(presentation_id,tenant_id,user_id,title,pages,style_id,document,revision) SELECT id,tenant_id,user_id,title,pages,style_id,document,revision FROM ai_workspace_presentations WHERE id=$1`, out.ID)
	if e != nil {
		return
	}
	_, e = tx.Exec(ctx, `DELETE FROM ai_workspace_presentation_versions WHERE presentation_id=$1 AND revision<=$2`, out.ID, out.Revision-20)
	if e != nil {
		return
	}
	raw, e = json.Marshal(out)
	if e != nil {
		return
	}
	_, e = tx.Exec(ctx, `INSERT INTO ai_workspace_presentation_mutations(scope,key,fingerprint,presentation_id,tenant_id,user_id,result) VALUES($1,$2,$3,$4,$5,$6,$7)`, key.Scope, key.Key, key.Fingerprint, out.ID, a.TenantID, a.UserID, raw)
	if e != nil {
		return out, classify(e)
	}
	e = classify(tx.Commit(ctx))
	return
}
