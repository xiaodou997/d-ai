package pg_test

import (
	"context"
	"testing"
	"time"

	"xiaodou/dai/internal/dbtest"
	"xiaodou/dai/internal/payment"
	paymentpg "xiaodou/dai/internal/payment/pg"
)

func TestRechargeRefundsUseCompletionTimeAndOneRowPerOrder(t *testing.T) {
	ctx := t.Context()
	pool, cleanup, err := dbtest.OpenIsolatedSchemaPool(ctx, dbtest.PoolOptions{MaxConns: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cleanup(context.Background()) })
	start := time.Date(2026, 12, 26, 0, 0, 0, 0, time.FixedZone("CST", 8*3600))
	_, err = pool.Exec(ctx, `WITH created AS (
 INSERT INTO pay_orders(order_id,out_trade_no,scene,tenant_id,user_id,payment_amount_minor,gross_amount_micro_usd,credited_amount_micro_usd,status,fulfillment_status,refund_status,paid_at,created_at,expires_at)
 SELECT id,'m-'||id,CASE WHEN id='b' THEN 'tenant_topup' ELSE 'user_topup' END,'tenant',CASE WHEN id!='b' THEN 'user' END,amount,1000000,1000000,'paid','reversed','refunded',
 $1::timestamptz-interval '2 days',$1::timestamptz-interval '3 days',$1::timestamptz-interval '1 day' FROM (VALUES ('a',123),('b',455),('end',345),('early',234)) s(id,amount)
 RETURNING order_id,payment_amount_minor)
 INSERT INTO pay_refunds(refund_id,payment_order_id,refund_method,refund_reference,channel_refund_id,refund_amount_minor,refunded_at,reason,operator_id,created_at)
 SELECT 'refund-'||order_id,order_id,CASE WHEN order_id='a' THEN 'wechat' ELSE 'offline' END,'ref-%-'||order_id,CASE WHEN order_id='a' THEN 'wx-abc' END,payment_amount_minor,
 $1::timestamptz+CASE order_id WHEN 'end' THEN interval '24 hours' WHEN 'early' THEN interval '-1 microsecond' ELSE interval '0 hours' END,
 'test','op',$1::timestamptz+interval '2 days' FROM created`, start)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO bill_recharge_orders(order_id,order_type,tenant_id,user_id,credit_amount,paid_amount,payment_order_id,operator_id)
 VALUES ('user-credit','online_user_topup','tenant','user',1000000,123,'a','op'),('income','user_topup_income','tenant',NULL,900000,123,'a','op')`)
	if err != nil {
		t.Fatal(err)
	}
	q := payment.RechargeRefundQuery{From: start, To: start.AddDate(0, 0, 1), Page: 1, Size: 1}
	for _, want := range []string{"b", "a", ""} {
		result, err := paymentpg.ListRechargeRefunds(ctx, pool, q)
		if err != nil || result.Total != 2 || result.TotalMinor != 578 || result.WechatMinor != 123 || result.OfflineMinor != 455 {
			t.Fatalf("page %+v err %v", result, err)
		}
		if want == "" {
			if len(result.Items) != 0 {
				t.Fatal("nonempty last page")
			}
			break
		}
		if len(result.Items) != 1 || result.Items[0].OrderID != want {
			t.Fatal(result)
		}
		row := result.Items[0]
		orig, err := paymentpg.GetAdminRechargeOrder(ctx, pool, row.OrderID)
		if err != nil || orig.Refund == nil || orig.Refund.RefundID != row.RefundID || orig.Refund.RefundAmountMinor != row.RefundAmountMinor || orig.Refund.CreatedAt != row.RecordedAt || row.RefundedAt != start.UnixMilli() || row.RecordedAt <= q.To.UnixMilli() || row.PaidAt == nil || *row.PaidAt >= row.RefundedAt {
			t.Fatalf("original %+v row %+v err %v", orig, row, err)
		}
		q.Page++
	}
	q.Page = 1
	q.Method = "wechat"
	for _, keyword := range []string{"WX-ABC", "ref-%-a", "refund-a", "m-a", "_"} {
		q.Keyword = keyword
		page, err := paymentpg.ListRechargeRefunds(ctx, pool, q)
		if err != nil || page.OfflineMinor != 0 || keyword != "_" && (page.Total != 1 || page.TotalMinor != 123) || keyword == "_" && page.Total != 0 {
			t.Fatalf("keyword %s page %+v err %v", keyword, page, err)
		}
	}
}
