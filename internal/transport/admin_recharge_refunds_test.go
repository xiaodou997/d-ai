package transport

import (
	"context"
	"github.com/danielgtaylor/huma/v2/humatest"
	"net/http"
	"testing"
	"time"
	"xiaodou/dai/internal/payment"
)

type refundListSpy struct {
	AdminPaymentHTTPService
	calls int
	query payment.RechargeRefundQuery
}

func (s *refundListSpy) ListRechargeRefunds(_ context.Context, q payment.RechargeRefundQuery) (payment.RechargeRefundPage, error) {
	s.calls++
	s.query = q
	return payment.RechargeRefundPage{Total: 1, TotalMinor: 120}, nil
}
func TestRechargeRefundReportAccessAndInterval(t *testing.T) {
	spy := &refundListSpy{}
	_, api := humatest.New(t)
	registerAdminPayment(api, paymentModule{admin: spy})
	if res := api.Get("/api/v1/admin/recharge-refunds?timeFrom=1&timeTo=2"); res.Code != http.StatusUnauthorized || spy.calls != 0 {
		t.Fatalf("anonymous status %d calls %d", res.Code, spy.calls)
	}
	h := adminPaymentHandlers{svc: spy}
	in := adminRechargeRefundsInput{TimeFrom: 101, TimeTo: 101, Method: "offline", Keyword: "receipt", Page: 2, Size: 20}
	for _, end := range []int64{100, 101, 101 + (94 * 24 * time.Hour).Milliseconds()} {
		in.TimeTo = end
		if _, err := h.listRechargeRefunds(t.Context(), &in); err == nil || spy.calls > 0 {
			t.Fatal("invalid window reached repository")
		}
	}
	in.TimeTo = 4102
	out, err := h.listRechargeRefunds(t.Context(), &in)
	if err != nil || out.Body.TotalMinor != 120 || spy.calls != 1 || spy.query.From.UnixMilli() != 101 || spy.query.To.UnixMilli() != 4102 || spy.query.Keyword != "receipt" || spy.query.Page != 2 || spy.query.Method != "offline" {
		t.Fatalf("query %+v err %v", spy.query, err)
	}
}
