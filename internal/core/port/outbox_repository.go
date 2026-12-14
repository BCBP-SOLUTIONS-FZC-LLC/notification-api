package port

import (
	"context"
	"encoding/json"

	events "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-events/v2/pkg/events"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
)

// OutboxRepository writes domain events to outbox_events within a transaction (OB-1, OB-2).
// The row and the business DB mutation commit together; notification-router relays them to SNS.
type OutboxRepository interface {
	EnqueueEvent(ctx context.Context, tx pgcommon.Tx, env events.Envelope[json.RawMessage]) error
}
