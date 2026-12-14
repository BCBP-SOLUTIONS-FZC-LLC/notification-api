package valkey

import (
	"context"
	"errors"
	"fmt"

	"github.com/redis/go-redis/v9"
)

// LLD §6.1: the unread count key has no expiry (persistent).
// Drift is corrected by the notification-jobs unread-reconcile CronJob (*/30 * * * *).

// UnreadStore manages the per-user unread notification count in Valkey.
// The key is notif:unread:<tenant_id>:<user_id>.
// All operations are best-effort: callers must tolerate errors gracefully;
// drift is corrected by the notification-jobs unread-reconcile CronJob.
type UnreadStore interface {
	// Get returns the current unread count. ok is false when the key is absent
	// (cache miss), in which case callers should fall back to Postgres.
	Get(ctx context.Context, tenantID, userID string) (count int64, ok bool, err error)

	// Increment increments the unread count by 1. Used by the router after
	// writing a new notification row.
	Increment(ctx context.Context, tenantID, userID string) error

	// Decrement atomically decrements the unread count, flooring at 0.
	// If the key does not exist, it is set to 0 (no-op). The floor prevents
	// the count from going negative if Valkey and Postgres diverge.
	Decrement(ctx context.Context, tenantID, userID string) error

	// SetZero sets the unread count to 0. Used after mark-all-read (U-5)
	// where all rows have been cleared and a hard reset is correct.
	SetZero(ctx context.Context, tenantID, userID string) error

	// Invalidate deletes the key so the next read falls back to SQL.
	Invalidate(ctx context.Context, tenantID, userID string) error
}

// floorDecrLua atomically decrements the key, clamping at 0.
// If the key is absent, it sets it to 0.
var floorDecrLua = redis.NewScript(`
local v = redis.call('GET', KEYS[1])
if v == false then
    redis.call('SET', KEYS[1], '0')
    return 0
end
local n = tonumber(v)
if n > 0 then
    return redis.call('DECR', KEYS[1])
else
    redis.call('SET', KEYS[1], '0')
    return 0
end
`)

type redisUnreadStore struct {
	rdb *redis.Client
}

// NewUnreadStore returns an UnreadStore backed by a Valkey / Redis client.
func NewUnreadStore(rdb *redis.Client) UnreadStore {
	return &redisUnreadStore{rdb: rdb}
}

func (s *redisUnreadStore) Get(ctx context.Context, tenantID, userID string) (int64, bool, error) {
	key := unreadKey(tenantID, userID)
	val, err := s.rdb.Get(ctx, key).Int64()
	if errors.Is(err, redis.Nil) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return val, true, nil
}

func (s *redisUnreadStore) Increment(ctx context.Context, tenantID, userID string) error {
	return s.rdb.Incr(ctx, unreadKey(tenantID, userID)).Err()
}

func (s *redisUnreadStore) Decrement(ctx context.Context, tenantID, userID string) error {
	return floorDecrLua.Run(ctx, s.rdb, []string{unreadKey(tenantID, userID)}).Err()
}

// SetZero hard-resets the count to 0 with no expiry (persistent per LLD §6.1).
func (s *redisUnreadStore) SetZero(ctx context.Context, tenantID, userID string) error {
	return s.rdb.Set(ctx, unreadKey(tenantID, userID), 0, 0).Err()
}

func (s *redisUnreadStore) Invalidate(ctx context.Context, tenantID, userID string) error {
	key := unreadKey(tenantID, userID)
	return s.rdb.Del(ctx, key).Err()
}

func unreadKey(tenantID, userID string) string {
	return fmt.Sprintf("notif:unread:%s:%s", tenantID, userID)
}
