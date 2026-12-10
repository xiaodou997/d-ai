package redis

import (
	"testing"
	"time"

	miniredis "github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"

	"xiaodou/dai/internal/ai/routing"
)

func TestResponseAnchorIsolationAndExpiry(t *testing.T) {
	server := miniredis.RunT(t)
	client := goredis.NewClient(&goredis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	store := NewRedisSticky(client)
	ctx := t.Context()
	origin := routing.ResponseAnchor{RouteID: "original", EndpointID: "endpoint-1", UpstreamModel: "model"}
	other := routing.ResponseAnchor{RouteID: "other", EndpointID: "endpoint-2", UpstreamModel: "model"}
	if err := store.SetResponseAnchor(ctx, "tenant", "key-1", "response", origin); err != nil {
		t.Fatal(err)
	}
	if err := store.SetResponseAnchor(ctx, "tenant", "key-1", "response", origin); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetResponseAnchor(ctx, "tenant", "key-1", "response")
	if err != nil || got == nil || *got != origin {
		t.Fatalf("read original: anchor=%+v err=%v", got, err)
	}
	got, err = store.GetResponseAnchor(ctx, "tenant", "key-2", "response")
	if err != nil || got != nil {
		t.Fatalf("cross-key lookup: anchor=%+v err=%v", got, err)
	}
	if err := store.SetResponseAnchor(ctx, "tenant", "key-1", "response", other); err != nil {
		t.Fatal(err)
	}
	got, err = store.GetResponseAnchor(ctx, "tenant", "key-1", "response")
	if err != nil || got != nil {
		t.Fatalf("ambiguous response: anchor=%+v err=%v", got, err)
	}
	server.FastForward(24 * time.Hour)
	if err := store.SetResponseAnchor(ctx, "tenant", "key-1", "response", other); err != nil {
		t.Fatal(err)
	}
	got, err = store.GetResponseAnchor(ctx, "tenant", "key-1", "response")
	if err != nil || got == nil || *got != other {
		t.Fatalf("read after expiry: anchor=%+v err=%v", got, err)
	}
}
