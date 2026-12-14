package port

import (
	"context"
	"encoding/json"

	events "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-events/v2/pkg/events"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
)

// ── Outbound repository / external-service interfaces ─────────────────────
// Concrete implementations live in internal/adapter/outbound/.
// Services depend on these ports, not on concrete adapter types — mirroring
// the commercial-entailment pattern (core/port/outbound.go).

// OutboxRepository writes domain events to outbox_events within a transaction (OB-1, OB-2).
// The row and the business DB mutation commit together; the router relays them to SNS.
type OutboxRepository interface {
	EnqueueEvent(ctx context.Context, tx pgcommon.Tx, env events.Envelope[json.RawMessage]) error
}

// UnreadCache manages the per-user unread notification count in Valkey (§6, U-3).
// Cache errors must never fail the business operation (the SQL fallback covers misses).
type UnreadCache interface {
	// Get returns (count, true, nil) on a cache hit; (0, false, nil) on a miss.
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

// OpenBaoClient abstracts OpenBao KV v2 operations for Slack bot token storage (T-5, T-7, CB-1).
type OpenBaoClient interface {
	WriteSecret(ctx context.Context, path string, data map[string]any) error
	DeleteSecret(ctx context.Context, path string) error
	ReadSecret(ctx context.Context, path string) (map[string]any, error)
}
