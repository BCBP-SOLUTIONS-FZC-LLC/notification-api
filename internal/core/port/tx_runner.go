package port

import (
	"context"

	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
)

// TxRunner is the seam services use to run business writes and outbox enqueues
// atomically (OB-1). The concrete implementation is postgres.TxRunner which
// opens a pgcommon transaction and commits the business DB mutation and the
// outbox row together. Services depend on this port; they never touch
// pgcommon.Pool or pgx directly — mirroring the IAM org-membership pattern.
type TxRunner interface {
	RunInTx(ctx context.Context, fn func(ctx context.Context, tx pgcommon.Tx) error) error
}
