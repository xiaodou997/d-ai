package pg

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"xiaodou/dai/internal/payment"
)

// One row per payment refund. Credit lots and their reversals are separate
// ledger entries, and joining those would multiply the external payment.
const completedRefundsSQL = ` FROM pay_refunds f
 JOIN pay_orders p ON p.order_id=f.payment_order_id
 LEFT JOIN iam_tenants t ON t.tenant_id=p.tenant_id
 LEFT JOIN iam_accounts u ON u.tenant_id=p.tenant_id AND u.user_id=p.user_id AND u.user_type=4
 WHERE f.status='completed' AND f.refunded_at >= $1 AND f.refunded_at < $2
 AND ($3='' OR f.refund_method=$3)
 AND ($4='' OR strpos(lower(concat_ws(' ',f.refund_id,f.refund_reference,f.channel_refund_id,
 p.order_id,p.out_trade_no,p.transaction_id,p.tenant_id,p.user_id,t.tenant_name,u.username)),lower($4))>0)`

func ListRechargeRefunds(ctx context.Context, pool *pgxpool.Pool, q payment.RechargeRefundQuery) (payment.RechargeRefundPage, error) {
	page := payment.RechargeRefundPage{Items: []payment.RechargeRefundRow{}}
	// Keep totals consistent with paginated rows even during a late registration.
	err := pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		args := []any{q.From, q.To, q.Method, q.Keyword}
		if err := tx.QueryRow(ctx, `SELECT count(*),COALESCE(sum(f.refund_amount_minor),0),
 COALESCE(sum(f.refund_amount_minor) FILTER(WHERE f.refund_method='wechat'),0),
 COALESCE(sum(f.refund_amount_minor) FILTER(WHERE f.refund_method='offline'),0)`+completedRefundsSQL, args...).Scan(&page.Total, &page.TotalMinor, &page.WechatMinor, &page.OfflineMinor); err != nil {
			return err
		}
		if page.Total == 0 {
			return nil
		}
		rows, err := tx.Query(ctx, `SELECT p.order_id,f.refund_id,f.refund_method,f.refund_reference,COALESCE(f.channel_refund_id,''),
 f.refund_amount_minor,f.refunded_at,f.created_at,p.paid_at,p.tenant_id,COALESCE(t.tenant_name,''),COALESCE(p.user_id,''),COALESCE(u.username,''),
 CASE WHEN p.scene='user_topup' THEN 'user' ELSE 'tenant' END`+completedRefundsSQL+`
 ORDER BY f.refunded_at DESC, f.refund_id DESC LIMIT $5 OFFSET $6`, append(args, q.Size, int64(q.Page-1)*int64(q.Size))...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item payment.RechargeRefundRow
			var refundedAt, recordedAt time.Time
			var paidAt *time.Time
			if err = rows.Scan(&item.OrderID, &item.RefundID, &item.Method, &item.RefundReference, &item.ChannelRefundID, &item.RefundAmountMinor, &refundedAt, &recordedAt, &paidAt, &item.TenantID, &item.TenantName, &item.UserID, &item.Username, &item.TargetType); err != nil {
				return err
			}
			item.RefundedAt, item.RecordedAt, item.PaidAt = refundedAt.UnixMilli(), recordedAt.UnixMilli(), timeMillis(paidAt)
			page.Items = append(page.Items, item)
		}
		return rows.Err()
	})
	return page, err
}
