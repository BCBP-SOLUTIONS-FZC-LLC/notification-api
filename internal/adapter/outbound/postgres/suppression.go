package repo

import (
	"context"

	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"

	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
)

// SuppressionRepo calls the SECURITY DEFINER functions defined in notification-common.
// The API has no direct grant on email_suppressions; all access goes through these functions.
type SuppressionRepo struct{}

// Find checks whether the given HMAC-SHA256 address hash is in the suppression list.
// addressHash must be computed by notification-common/pkg/addr.Hasher.Email.
func (r *SuppressionRepo) Find(ctx context.Context, tx pgcommon.Tx, addressHash []byte) (domain.SuppressionResult, error) {
	const sql = `SELECT reason, created_at FROM email_suppression_find($1)`

	var res domain.SuppressionResult
	err := tx.QueryRow(ctx, sql, addressHash).Scan(&res.Reason, &res.CreatedAt)
	if err == pgcommon.ErrNoRows {
		return domain.SuppressionResult{Suppressed: false}, nil
	}
	if err != nil {
		return domain.SuppressionResult{}, err
	}
	res.Suppressed = true
	return res, nil
}

// Remove calls email_suppression_remove; no-op if the hash is not present.
func (r *SuppressionRepo) Remove(ctx context.Context, tx pgcommon.Tx, addressHash []byte) error {
	const sql = `SELECT email_suppression_remove($1)`
	_, err := tx.Exec(ctx, sql, addressHash)
	return err
}
