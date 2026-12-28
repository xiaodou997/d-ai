package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
	"xiaodou/dai/internal/ai/accesscheck"
	"xiaodou/dai/internal/ai/billingcontrol"
	"xiaodou/dai/internal/ai/commercial"
	coreruntime "xiaodou/dai/internal/ai/core/runtime"
	dbgen "xiaodou/dai/internal/ai/db/gen"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/gateway"
	"xiaodou/dai/internal/ai/routing"
	"xiaodou/dai/internal/ai/secret"
	"xiaodou/dai/internal/ai/subscription"
	"xiaodou/dai/internal/ai/testsupport"
	"xiaodou/dai/internal/billing/ledger"
	"xiaodou/dai/libs/go/banstate"
)

func TestAccessCheckReadOnlyRuntime(t *testing.T) {
	ctx := t.Context()
	pool, cleanup, err := testsupport.OpenAsyncTaskTestPool(ctx, testsupport.AsyncTaskPoolOptions{MaxConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cleanup(context.Background()) })
	const user = "check-user"
	const master = "0123456789abcdef0123456789abcdef"
	seedDirectBillingAccounts(t, ctx, pool, catalogTenantID, user, "check")
	seedModelCatalog(t, ctx, pool)
	grantTestBalance(t, ctx, pool, ledger.Ref{ID: catalogTenantID, TenantID: catalogTenantID, Kind: ledger.KindTenant}, 1000000)
	grantTestBalance(t, ctx, pool, ledger.Ref{ID: user, TenantID: catalogTenantID, Kind: ledger.KindUser}, 3000000)
	encrypted, err := secret.EncryptProviderKey(master, "private-test-secret")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE ai_upstream_accounts SET api_key_ciphertext=$1 WHERE id=$2`, encrypted, catalogAccountID); err != nil {
		t.Fatal(err)
	}
	q := dbgen.New(pool)
	groups := commercial.NewService(NewCommercialRepo(q, pool))
	binder := NewRuntimeTargetBinder(q, pool, master)
	planner := coreruntime.NewResolver(coreruntime.NewPlanner(groups), coreruntime.NewCachedBindingResolver(binder.ReadOnly(), coreruntime.BindingResolverOptions{DisableCache: true, Authorizer: NewRuntimeBindingAuthorizer(pool)}))
	mini := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mini.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	svc := accesscheck.Service{Directory: NewRouteInspector(pool), Bans: banstate.NewChecker(client), Groups: groups,
		Balances: NewRuntimeBalanceResolver(pool), Plans: subscription.NewService(NewSubscriptionRepo(q, pool), nil, nil),
		Selector: gateway.NewRuntimeRouteSelector(planner, zap.NewNop()),
		Pricing:  NewPriceBookBiller(billingcontrol.New(NewPriceBookRepo(q, pool), nil), q, pool),
		Lines:    &accesscheck.Lines{Availability: routing.NewRedisAvailability(client)}}
	if _, err = pool.Exec(ctx, "SET default_transaction_read_only=on"); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = pool.Exec(ctx, "SET default_transaction_read_only=off") }()
	in := accesscheck.Query{TenantID: catalogTenantID, UserID: user, Kind: "chat"}
	report, err := svc.Check(ctx, in)
	if err != nil || len(report.Groups) != 1 || report.GroupID != catalogPublicGroupID || report.Model != "chat-model" || len(report.Checks) != 11 {
		t.Fatalf("report %+v %v", report, err)
	}
	for _, item := range report.Checks {
		if item.State != "ok" {
			t.Fatalf("unexpected check %+v", report)
		}
	}
	raw, _ := json.Marshal(report)
	for _, secret := range []string{catalogAccountID, catalogPrivateGroupID, "private-test-secret", "upstream.example", "vendor-chat", "catalog-account", encrypted} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("exposed private routing data")
		}
	}
	if len(mini.Keys()) != 0 || binder.readOnly {
		t.Fatal("changed routing state")
	}
	in.GroupID = catalogPrivateGroupID
	denied, err := svc.Check(ctx, in)
	if err != nil || denied.Checks[len(denied.Checks)-1].State != "action" || len(denied.Models) != 0 {
		t.Fatalf("private group: %+v %v", denied, err)
	}
	in.GroupID = ""
	in.Model = "unpriced-model"
	missing, err := svc.Check(ctx, in)
	if err != nil || missing.Checks[len(missing.Checks)-1].Key != "price" || missing.Checks[len(missing.Checks)-1].State != "action" {
		t.Fatalf("unpriced model: %+v %v", missing, err)
	}
	in.TenantID = "foreign"
	if _, err = svc.Check(ctx, in); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("foreign tenant: %v", err)
	}
}
