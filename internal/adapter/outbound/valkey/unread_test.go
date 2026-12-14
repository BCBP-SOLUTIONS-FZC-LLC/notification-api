// Package valkey — unread_test.go
// Tests the per-user unread notification count store (LLD §6).
// Uses miniredis so no real Redis/Valkey server is needed.
package valkey

import (
	"context"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Compile-time interface check.
var _ UnreadStore = (*redisUnreadStore)(nil)

func newTestStore(t *testing.T) (UnreadStore, *miniredis.Miniredis) {
	t.Helper()
	mr, err := miniredis.Run()
	require.NoError(t, err)
	t.Cleanup(mr.Close)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	return NewUnreadStore(rdb), mr
}

// ── unreadKey (pure function) ──────────────────────────────────────────────

func TestUnreadKey_Format(t *testing.T) {
	assert.Equal(t, "notif:unread:tenant-123:user-456", unreadKey("tenant-123", "user-456"))
}

func TestUnreadKey_UniquePerCombination(t *testing.T) {
	k1 := unreadKey("t1", "u1")
	k2 := unreadKey("t1", "u2")
	k3 := unreadKey("t2", "u1")
	assert.NotEqual(t, k1, k2)
	assert.NotEqual(t, k1, k3)
	assert.NotEqual(t, k2, k3)
}

func TestUnreadKey_SameInputsSameOutput(t *testing.T) {
	assert.Equal(t, unreadKey("t", "u"), unreadKey("t", "u"))
}

// ── NewUnreadStore ─────────────────────────────────────────────────────────

func TestNewUnreadStore_ReturnsNonNil(t *testing.T) {
	store := NewUnreadStore(nil)
	assert.NotNil(t, store)
}

// ── Get ───────────────────────────────────────────────────────────────────

// U-3-CACHE-MISS: absent key → ok=false, count=0, no error
func TestGet_KeyAbsent_ReturnsMissAndZero(t *testing.T) {
	store, _ := newTestStore(t)
	count, ok, err := store.Get(context.Background(), "tenant1", "user1")
	require.NoError(t, err)
	assert.False(t, ok, "absent key → cache miss (ok=false)")
	assert.Equal(t, int64(0), count)
}

// U-3-CACHE-HIT: existing key → ok=true, correct count
func TestGet_KeyPresent_ReturnsHitAndCount(t *testing.T) {
	store, mr := newTestStore(t)
	require.NoError(t, mr.Set(unreadKey("t", "u"), "7"))
	count, ok, err := store.Get(context.Background(), "t", "u")
	require.NoError(t, err)
	assert.True(t, ok, "existing key → cache hit")
	assert.Equal(t, int64(7), count)
}

// key="0" is a hit, not a miss (zero unread count is legitimate)
func TestGet_KeyZero_IsHit(t *testing.T) {
	store, mr := newTestStore(t)
	require.NoError(t, mr.Set(unreadKey("t", "u"), "0"))
	count, ok, err := store.Get(context.Background(), "t", "u")
	require.NoError(t, err)
	assert.True(t, ok, "key='0' is still a cache hit")
	assert.Equal(t, int64(0), count)
}

// ── Increment ─────────────────────────────────────────────────────────────

func TestIncrement_KeyAbsent_Creates(t *testing.T) {
	store, _ := newTestStore(t)
	require.NoError(t, store.Increment(context.Background(), "t", "u"))
	count, ok, _ := store.Get(context.Background(), "t", "u")
	assert.True(t, ok)
	assert.Equal(t, int64(1), count)
}

func TestIncrement_MultipleTimesAccumulates(t *testing.T) {
	store, _ := newTestStore(t)
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		require.NoError(t, store.Increment(ctx, "t", "u"))
	}
	count, _, _ := store.Get(ctx, "t", "u")
	assert.Equal(t, int64(5), count)
}

// ── Decrement (Lua floor-clamped at 0, LLD §6.2) ─────────────────────────

// U-4-DECR: positive count decrements by 1
func TestDecrement_PositiveKey_DecrementsByOne(t *testing.T) {
	store, mr := newTestStore(t)
	require.NoError(t, mr.Set(unreadKey("t", "u"), "3"))
	require.NoError(t, store.Decrement(context.Background(), "t", "u"))
	count, _, _ := store.Get(context.Background(), "t", "u")
	assert.Equal(t, int64(2), count)
}

// U-4-DECR-FLOOR: Lua clamps at 0 — never goes negative
func TestDecrement_AtZero_ClampsAtZero(t *testing.T) {
	store, mr := newTestStore(t)
	require.NoError(t, mr.Set(unreadKey("t", "u"), "0"))
	require.NoError(t, store.Decrement(context.Background(), "t", "u"))
	count, ok, _ := store.Get(context.Background(), "t", "u")
	assert.True(t, ok)
	assert.Equal(t, int64(0), count, "floor clamp: never negative")
}

// U-4-DECR-ABSENT: absent key → Lua sets to 0
func TestDecrement_KeyAbsent_SetsZero(t *testing.T) {
	store, _ := newTestStore(t)
	require.NoError(t, store.Decrement(context.Background(), "t", "u"))
	count, ok, _ := store.Get(context.Background(), "t", "u")
	assert.True(t, ok)
	assert.Equal(t, int64(0), count)
}

// ── SetZero ───────────────────────────────────────────────────────────────

// U-5-SETZERO: hard-resets existing count to 0
func TestSetZero_ResetsToZero(t *testing.T) {
	store, mr := newTestStore(t)
	require.NoError(t, mr.Set(unreadKey("t", "u"), "42"))
	require.NoError(t, store.SetZero(context.Background(), "t", "u"))
	count, ok, _ := store.Get(context.Background(), "t", "u")
	assert.True(t, ok, "SetZero must create/update the key")
	assert.Equal(t, int64(0), count)
}

// LLD §6.1: no expiry set (persistent key)
func TestSetZero_NoExpiry(t *testing.T) {
	store, mr := newTestStore(t)
	require.NoError(t, store.SetZero(context.Background(), "t", "u"))
	ttl := mr.TTL(unreadKey("t", "u"))
	assert.Equal(t, 0, int(ttl.Seconds()), "LLD §6.1: unread key must have no expiry")
}

// ── Invalidate ────────────────────────────────────────────────────────────

func TestInvalidate_ExistingKey_DeletesIt(t *testing.T) {
	store, mr := newTestStore(t)
	require.NoError(t, mr.Set(unreadKey("t", "u"), "5"))
	require.NoError(t, store.Invalidate(context.Background(), "t", "u"))
	_, ok, _ := store.Get(context.Background(), "t", "u")
	assert.False(t, ok, "invalidated key → cache miss")
}

func TestInvalidate_AbsentKey_NoError(t *testing.T) {
	store, _ := newTestStore(t)
	assert.NoError(t, store.Invalidate(context.Background(), "t", "u"),
		"DEL on absent key must not error")
}
