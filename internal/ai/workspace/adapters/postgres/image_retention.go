package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"xiaodou/dai/internal/ai/workspace/ports"
)

func (s *AssetStore) ImageRetention(ctx context.Context) (ports.ImageRetentionPolicy, error) {
	p := ports.ImageRetentionPolicy{Hours: 24}
	var raw []byte
	e := s.pool.QueryRow(ctx, `SELECT value FROM sys_settings WHERE key='generated_image_retention'`).Scan(&raw)
	if errors.Is(e, pgx.ErrNoRows) {
		return p, nil
	}
	if e != nil {
		return p, e
	}
	e = json.Unmarshal(raw, &p)
	return p, e
}
func (s *AssetStore) SetImageRetention(ctx context.Context, p ports.ImageRetentionPolicy, actor string) error {
	raw, e := json.Marshal(p)
	if e != nil {
		return e
	}
	_, e = s.pool.Exec(ctx, `INSERT INTO sys_settings(key,value,updated_by) VALUES('generated_image_retention',$1,$2) ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value,updated_by=EXCLUDED.updated_by,updated_at=now()`, raw, actor)
	return e
}
