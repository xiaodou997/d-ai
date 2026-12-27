package proxy

import (
	"context"
	"testing"

	"xiaodou/dai/internal/clientsecret"
	"xiaodou/dai/internal/dbtest"
)

func TestUpsertKeepsPasswordWhenUpdateOmitsIt(t *testing.T) {
	ctx := context.Background()
	pool, cleanup, err := dbtest.OpenIsolatedSchemaPool(ctx, dbtest.PoolOptions{MaxConns: 2})
	if err != nil {
		t.Skipf("database unavailable: %v", err)
	}
	t.Cleanup(func() { _ = cleanup(context.Background()) })
	if err := clientsecret.Configure("0123456789abcdef0123456789abcdef"); err != nil {
		t.Fatalf("configure test cipher: %v", err)
	}

	service := NewService(pool, nil)
	created, err := service.Upsert(ctx, "", UpsertInput{
		Name:      "password-regression",
		ProxyType: "http",
		Endpoint:  "http://proxy.example.com:8080",
		Username:  "tester",
		Password:  "initial-secret",
		Weight:    1,
		Status:    "disabled",
	}, "test")
	if err != nil {
		t.Fatalf("create proxy node: %v", err)
	}

	var before string
	if err := pool.QueryRow(ctx, `SELECT proxy_password_enc FROM ai_proxy_nodes WHERE id = $1`, created.ID).Scan(&before); err != nil {
		t.Fatalf("read initial password: %v", err)
	}
	if before == "" {
		t.Fatal("expected encrypted password")
	}

	_, err = service.Upsert(ctx, created.ID, UpsertInput{
		Name:      "password-regression-updated",
		ProxyType: "http",
		Endpoint:  "http://proxy.example.com:8080",
		Username:  "tester",
		Weight:    2,
		Status:    "active",
	}, "test")
	if err != nil {
		t.Fatalf("update proxy node: %v", err)
	}
	var after string
	if err := pool.QueryRow(ctx, `SELECT proxy_password_enc FROM ai_proxy_nodes WHERE id = $1`, created.ID).Scan(&after); err != nil {
		t.Fatalf("read updated password: %v", err)
	}
	if after != before {
		t.Fatalf("password changed when update omitted it")
	}
}
