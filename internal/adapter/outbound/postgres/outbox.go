// Package repo — outbox.go
//
// All outbox writes are delegated to notification-common/pkg/store.EnqueueEvent,
// which validates the envelope and calls platform-events/v2's outbox.Enqueue.
// No application-layer SQL: the platform library owns the INSERT into outbox_events,
// the CloudEvents envelope structure, and idempotency-key generation.
//
// §3.1  "platform-events/v2 | Outbox write (outbox.Enqueue)"
// §3.2  "No direct AWS SDK — Outbox writes only via platform-events/v2."
// §7.4  OB-1: write is inside the same RunInTx as the business DB mutation.
//
//	OB-2: the API never reads, updates, or deletes outbox rows.
package repo

import (
	"context"
	"encoding/json"

	ncstore "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-common/pkg/store"
	events "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-events/v2/pkg/events"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
)

// OutboxRepo delegates outbox writes to notification-common/pkg/store.EnqueueEvent,
// which validates the envelope as a notification.events type and writes it to
// outbox_events via platform-events/v2's outbox.Enqueue.
//
// All writes are atomic with the surrounding RunInTx (OB-1, EVT-1).
type OutboxRepo struct{}

// EnqueueEvent writes one validated notification.events CloudEvents envelope to
// outbox_events within tx. env must be produced by notifevents.New*() constructors
// (NewNotificationRead for U-4/U-5, NewNotificationCreated for I-1).
//
// Dispatch messages (notification-dispatch channel) are rejected with
// store.ErrNotDomainEvent — use store.EnqueueDispatch for those.
func (r *OutboxRepo) EnqueueEvent(ctx context.Context, tx pgcommon.Tx, env events.Envelope[json.RawMessage]) error {
	return ncstore.EnqueueEvent(ctx, tx, env)
}
