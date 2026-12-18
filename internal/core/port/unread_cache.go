package port

import "context"

// UnreadCache manages the per-user unread notification count in Valkey (§6, U-3).
// Cache errors must never fail the business operation — the SQL fallback covers misses.
type UnreadCache interface {
	// Get returns (count, true, nil) on a hit; (0, false, nil) on a miss.
	Get(ctx context.Context, tenantID, userID string) (int64, bool, error)
	// Increment adds 1 after a new notification is written (router/I-1).
	Increment(ctx context.Context, tenantID, userID string) error
	// Decrement subtracts 1 after mark-read (U-4), floor-clamped at zero.
	Decrement(ctx context.Context, tenantID, userID string) error
	// SetZero hard-resets the key to 0 after mark-all-read (U-5).
	SetZero(ctx context.Context, tenantID, userID string) error
	// Invalidate deletes the key so the next U-3 call falls back to SQL.
	Invalidate(ctx context.Context, tenantID, userID string) error
}
