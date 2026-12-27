package pg

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"xiaodou/dai/internal/billing"
	billingpg "xiaodou/dai/internal/billing/pg"
	systemports "xiaodou/dai/internal/system/ports"
)

// Pagination 分页参数
type Pagination struct {
	Page   int64 `json:"page"`
	Size   int64 `json:"size"`
	Offset int64 `json:"-"`
}

func NewPagination(page, size int64) Pagination {
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 10
	}
	return Pagination{Page: page, Size: size, Offset: (page - 1) * size}
}

type PaginatedResult[T any] struct {
	Records []T   `json:"records"`
	Total   int64 `json:"total"`
	Page    int64 `json:"page"`
	Size    int64 `json:"size"`
}

type SystemRepository struct {
	pool *pgxpool.Pool
}

var _ systemports.AdminDashboardReader = (*SystemRepository)(nil)

func NewSystemRepository(pool *pgxpool.Pool) *SystemRepository {
	return &SystemRepository{pool: pool}
}

type GlobalStatsRow = systemports.GlobalStats
type ConsumptionTrendRow = systemports.ConsumptionTrendPoint
type GetConsumptionTrendParams = systemports.ConsumptionTrendQuery
type ResourceStatisticsRow = systemports.ResourceStatistic
type GetResourceStatisticsParams = systemports.ResourceStatisticsQuery

// SettlementHealth reads admission, totals and examples from one PostgreSQL
// snapshot. Only unresolved work needs to be visited. Never project last_error,
// which can contain raw storage errors and is not a dashboard diagnostic.
func (r *SystemRepository) SettlementHealth(ctx context.Context) (systemports.SettlementHealth, error) {
	var health systemports.SettlementHealth
	var rows []byte
	err := r.pool.QueryRow(ctx, `
 WITH work AS (
    SELECT request_id, tenant_id, state, attempts, created_at, sealed_at, tenant_due, user_due,
           (`+billingpg.OverdueSettlementSQL+`) AS overdue
    FROM bill_settlements WHERE state IN ('pending','review')
 ), examples AS (
    (SELECT * FROM work WHERE state='review' ORDER BY sealed_at, request_id LIMIT 20)
    UNION ALL
    (SELECT * FROM work WHERE overdue ORDER BY sealed_at, request_id LIMIT 20)
 )
 SELECT (`+billingpg.SettlementAdmissionSQL+`),
    (SELECT NOT accepting FROM bill_record_control WHERE singleton),
    floor(extract(epoch FROM now()) * 1000)::bigint,
    count(*) FILTER (WHERE state='pending'), count(*) FILTER (WHERE state='review'),
    count(*) FILTER (WHERE overdue),
    count(DISTINCT tenant_id) FILTER (WHERE overdue OR state='review'),
    greatest(0, floor(extract(epoch FROM now() - min(sealed_at) FILTER (WHERE state='pending'))))::bigint,
    coalesce(sum(tenant_due),0)::bigint, coalesce(sum(user_due),0)::bigint,
    (SELECT coalesce(jsonb_agg(jsonb_build_object(
        'requestId', request_id, 'tenantId', tenant_id, 'status', state, 'attempts', attempts,
        'createdTime', floor(extract(epoch FROM created_at)*1000)::bigint,
        'sealedTime', floor(extract(epoch FROM sealed_at)*1000)::bigint
    ) ORDER BY state DESC, sealed_at, request_id), '[]'::jsonb) FROM examples)
 FROM work`).Scan(&health.AdmissionOpen, &health.ControlPaused, &health.CheckedAt,
		&health.PendingCount, &health.ReviewCount, &health.OverdueCount, &health.BlockerTenants,
		&health.OldestPendingSeconds, &health.OpenTenantDueMicro, &health.OpenUserDueMicro, &rows)
	if err != nil {
		return health, err
	}
	if err = json.Unmarshal(rows, &health.Blockers); err != nil {
		return health, err
	}
	return health, nil
}

func (r *SystemRepository) GetGlobalStats(ctx context.Context, timeFrom, timeTo *time.Time) (systemports.GlobalStats, error) {
	var row systemports.GlobalStats
	var tenantRechargeMicro, tenantTotalMicro, userRechargeMicro, userTotalMicro int64
	err := r.pool.QueryRow(ctx, `
		SELECT
		  COALESCE((SELECT SUM(paid_amount) FROM system_recharge_projection WHERE order_type IN ('platform_to_tenant', 'online_tenant_topup') AND status = 'active' AND ($1::timestamptz IS NULL OR created_at >= $1::timestamptz) AND ($2::timestamptz IS NULL OR created_at < $2::timestamptz)), 0)::bigint,
		  COALESCE((SELECT SUM(credit_amount) FROM system_recharge_projection WHERE order_type IN ('platform_to_tenant', 'online_tenant_topup') AND status = 'active' AND ($1::timestamptz IS NULL OR created_at >= $1::timestamptz) AND ($2::timestamptz IS NULL OR created_at < $2::timestamptz)), 0)::bigint,
		  (SELECT COUNT(*) FROM system_identity_projection WHERE entity_kind = 'tenant' AND status = 'active')::bigint,
		  COALESCE((SELECT SUM(GREATEST(balance_micro, 0)) FROM system_balance_projection WHERE account_kind = 1), 0)::bigint,
		  COALESCE((SELECT SUM(paid_amount) FROM system_recharge_projection WHERE order_type IN ('tenant_to_user', 'online_user_topup') AND status = 'active' AND ($1::timestamptz IS NULL OR created_at >= $1::timestamptz) AND ($2::timestamptz IS NULL OR created_at < $2::timestamptz)), 0)::bigint,
		  COALESCE((SELECT SUM(credit_amount) FROM system_recharge_projection WHERE order_type IN ('tenant_to_user', 'online_user_topup') AND status = 'active' AND ($1::timestamptz IS NULL OR created_at >= $1::timestamptz) AND ($2::timestamptz IS NULL OR created_at < $2::timestamptz)), 0)::bigint,
		  (SELECT COUNT(*) FROM system_identity_projection WHERE entity_kind = 'user' AND ($1::timestamptz IS NULL OR created_at >= $1::timestamptz) AND ($2::timestamptz IS NULL OR created_at < $2::timestamptz))::bigint,
		  COALESCE((SELECT SUM(GREATEST(balance_micro, 0)) FROM system_balance_projection WHERE account_kind = 2), 0)::bigint
	`, timeFrom, timeTo).Scan(
		&row.TenantRechargePaidMinor, &tenantRechargeMicro,
		&row.ActiveTenants, &tenantTotalMicro,
		&row.UserRechargePaidMinor, &userRechargeMicro,
		&row.NewUsers, &userTotalMicro,
	)
	row.Currency = "USD"
	row.TenantRechargeAmountUSD = billing.MicroToUSD(tenantRechargeMicro)
	row.TenantTotalBalanceUSD = billing.MicroToUSD(tenantTotalMicro)
	row.UserRechargeAmountUSD = billing.MicroToUSD(userRechargeMicro)
	row.UserTotalBalanceUSD = billing.MicroToUSD(userTotalMicro)
	return row, err
}

func (r *SystemRepository) GetConsumptionTrend(ctx context.Context, params systemports.ConsumptionTrendQuery) ([]systemports.ConsumptionTrendPoint, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT date_trunc('day', created_at) AS day_bucket,
		       SUM(COALESCE(tenant_payable, 0) + COALESCE(user_charged, 0)) AS total
		FROM system_usage_projection
		WHERE billing_status = 'settled'
		  AND ($1::timestamptz IS NULL OR created_at >= $1::timestamptz)
		  AND ($2::timestamptz IS NULL OR created_at < $2::timestamptz)
		  AND ($3::text IS NULL OR tenant_id = $3::text)
		  AND ($4::bigint IS NULL OR
		       ($4::bigint = 1 AND tenant_payable > 0) OR
		       ($4::bigint = 2 AND user_charged > 0))
		GROUP BY day_bucket ORDER BY day_bucket
	`, params.TimeFrom, params.TimeTo, params.TenantID, params.AccountType)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []systemports.ConsumptionTrendPoint
	for rows.Next() {
		var r systemports.ConsumptionTrendPoint
		var totalMicro int64
		if err := rows.Scan(&r.Day, &totalMicro); err != nil {
			return nil, err
		}
		r.Total = billing.MicroToUSD(totalMicro)
		list = append(list, r)
	}
	return list, rows.Err()
}

func (r *SystemRepository) GetResourceStatistics(ctx context.Context, params systemports.ResourceStatisticsQuery) ([]systemports.ResourceStatistic, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT COALESCE(dt.request_source, '') AS client_id,
		       COALESCE(NULLIF(dt.request_source, ''), 'D-AI') AS client_name,
		       SUM(COALESCE(dt.tenant_payable, 0) + COALESCE(dt.user_charged, 0)) AS total
		FROM system_usage_projection dt
		WHERE dt.billing_status = 'settled'
		  AND ($1::timestamptz IS NULL OR dt.created_at >= $1::timestamptz)
		  AND ($2::timestamptz IS NULL OR dt.created_at < $2::timestamptz)
		  AND ($3::text IS NULL OR dt.tenant_id = $3::text)
		GROUP BY dt.request_source ORDER BY total DESC
	`, params.TimeFrom, params.TimeTo, params.TenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []systemports.ResourceStatistic
	for rows.Next() {
		var row systemports.ResourceStatistic
		var totalMicro int64
		if err := rows.Scan(&row.ClientID, &row.ClientName, &totalMicro); err != nil {
			return nil, err
		}
		row.Total = billing.MicroToUSD(totalMicro)
		list = append(list, row)
	}
	return list, rows.Err()
}
