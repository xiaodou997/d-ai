package subscription

import (
	"context"
	"testing"
	"time"
)

// Other repo methods are deliberately nil. An attempted activation or expiry
// in a support check fails this test immediately.
type previewRepo struct {
	Repo
	rows []Subscription
}

func (r *previewRepo) GetLiveSubs(context.Context, string, string) ([]Subscription, error) {
	return r.rows, nil
}
func TestPreviewGateDoesNotAdvanceQueue(t *testing.T) {
	now := time.Now()
	expired := now.Add(-time.Minute)
	ago := now.Add(-6 * time.Hour)
	limit := int64(10)
	sub := Subscription{ID: "s", Status: SubActive, TotalLimitMicro: 100, Window5hLimitMicro: &limit, Win5hStart: &now, Win5hUsedMicro: 10, GroupQuotaDebitMultipliers: map[string]float64{"g": 1}}
	repo := &previewRepo{rows: []Subscription{sub, {ID: "q", Status: SubPending}}}
	s := &Service{repo: repo}
	check := func(covered, pending bool) {
		t.Helper()
		got, waiting, err := s.PreviewGate(t.Context(), "t", "u")
		if err != nil || waiting != pending || got.Covered != covered || covered && got.GroupQuotaDebitMultipliers["g"] != 1 {
			t.Fatalf("got %+v pending=%v err=%v", got, waiting, err)
		}
	}
	check(false, false)
	repo.rows[0].Win5hStart = &ago
	check(true, false)
	repo.rows[0].TotalUsedMicro = 100
	check(false, false)
	repo.rows[0].ExpiresAt = &expired
	check(false, true)
	repo.rows = repo.rows[1:]
	check(false, true)
}
