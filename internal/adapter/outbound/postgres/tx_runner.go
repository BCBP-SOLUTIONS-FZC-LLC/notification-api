package repo

import (
	"context"

	port "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/port"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/jackc/pgx/v5"
)

// TxRunner is the concrete port.TxRunner backed by platform-pgcommon.
// Services receive this via dependency injection and never touch the pool directly.
type TxRunner struct {
	pool    *pgcommon.Pool
	options pgx.TxOptions // zero value = read-write, serializable default from pgcommon
}

// NewTxRunner creates a TxRunner for the given pool.
func NewTxRunner(pool *pgcommon.Pool) *TxRunner {
	return &TxRunner{pool: pool}
}

// RunInTx opens a transaction on the pool, calls fn with the transaction, and
// commits on success. Satisfies port.TxRunner.
func (r *TxRunner) RunInTx(ctx context.Context, fn func(ctx context.Context, tx pgcommon.Tx) error) error {
	return pgcommon.RunInTx(ctx, r.pool, r.options, func(ctx context.Context, tx pgx.Tx) error {
		return fn(ctx, tx)
	})
}

// Ensure TxRunner satisfies port.TxRunner at compile time.
var _ port.TxRunner = (*TxRunner)(nil)
