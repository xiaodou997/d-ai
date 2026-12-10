// Package redis provides Redis-backed routing store implementations.
package redis

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"

	"xiaodou/dai/internal/ai/routing"
)

const (
	stickyKeyPrefix = "dai:conversation"
	stickyTTL       = 24 * time.Hour
)

// stickyJSON is the on-wire JSON shape for a sticky binding stored in Redis.
type stickyJSON struct {
	TargetKind   string `json:"target_kind"`
	EndpointID   string `json:"endpoint_id,omitempty"`
	CredentialID string `json:"credential_id,omitempty"`
	RouteID      string `json:"route_id,omitempty"`
}

// RedisSticky implements routing.StickyStore using Redis.
type RedisSticky struct {
	rdb *redis.Client
}

// NewRedisSticky creates a RedisSticky backed by rdb.
func NewRedisSticky(rdb *redis.Client) *RedisSticky {
	return &RedisSticky{rdb: rdb}
}

func (s *RedisSticky) key(tenantID, identity, model, convID string) string {
	return fmt.Sprintf("%s:%s:%s:%s:%s", stickyKeyPrefix, tenantID, identity, model, convID)
}

// GetBinding returns the stored binding, or (nil, nil) when not found.
func (s *RedisSticky) GetBinding(ctx context.Context, tenantID, identity, model, convID string) (*routing.StickyBinding, error) {
	raw, err := s.rdb.Get(ctx, s.key(tenantID, identity, model, convID)).Bytes()
	if err == redis.Nil {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var j stickyJSON
	if err := json.Unmarshal(raw, &j); err != nil {
		return nil, err
	}
	return &routing.StickyBinding{
		TargetKind:   j.TargetKind,
		EndpointID:   j.EndpointID,
		CredentialID: j.CredentialID,
		RouteID:      j.RouteID,
	}, nil
}

// SetBinding persists a binding for stickyTTL (24 h).
func (s *RedisSticky) SetBinding(ctx context.Context, tenantID, identity, model, convID string, b *routing.StickyBinding) error {
	j := stickyJSON{
		TargetKind:   b.TargetKind,
		EndpointID:   b.EndpointID,
		CredentialID: b.CredentialID,
		RouteID:      b.RouteID,
	}
	raw, err := json.Marshal(j)
	if err != nil {
		return err
	}
	return s.rdb.Set(ctx, s.key(tenantID, identity, model, convID), raw, stickyTTL).Err()
}

// DeleteBinding removes the binding for a conversation.
func (s *RedisSticky) DeleteBinding(ctx context.Context, tenantID, identity, model, convID string) error {
	return s.rdb.Del(ctx, s.key(tenantID, identity, model, convID)).Err()
}

func responseAnchorKey(tenantID, identity, responseID string) string {
	digest := sha256.Sum256([]byte(tenantID + "\x00" + identity + "\x00" + responseID))
	return fmt.Sprintf("dai:responses-anchor:%x", digest)
}

func (s *RedisSticky) GetResponseAnchor(ctx context.Context, tenantID, identity, responseID string) (*routing.ResponseAnchor, error) {
	raw, err := s.rdb.Get(ctx, responseAnchorKey(tenantID, identity, responseID)).Bytes()
	if err == redis.Nil {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var anchor *routing.ResponseAnchor
	if err := json.Unmarshal(raw, &anchor); err != nil {
		return nil, err
	}
	return anchor, nil
}

// Ambiguous IDs cannot safely identify a continuation when two upstreams emit
// the same ID for the same caller. Keep the conflict until the normal expiry.
var saveResponseAnchor = redis.NewScript(`
local current = redis.call('GET', KEYS[1])
local anchor = ARGV[1]
if current and current ~= anchor then
    anchor = 'null'
end
return redis.call('SET', KEYS[1], anchor, 'PX', ARGV[2])
`)

func (s *RedisSticky) SetResponseAnchor(ctx context.Context, tenantID, identity, responseID string, anchor routing.ResponseAnchor) error {
	raw, err := json.Marshal(anchor)
	if err != nil {
		return err
	}
	return saveResponseAnchor.Run(ctx, s.rdb, []string{responseAnchorKey(tenantID, identity, responseID)}, raw, stickyTTL.Milliseconds()).Err()
}
