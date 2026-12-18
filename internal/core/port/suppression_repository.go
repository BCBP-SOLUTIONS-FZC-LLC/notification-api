package port

import (
	"context"

	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
)

// SuppressionRepository reaches email_suppressions through SECURITY DEFINER
// functions (LLD §4.3.7, ES-1–ES-2). The API has no direct grant on the table.
// The address hash is always computed by notification-common/pkg/addr.Hasher.
type SuppressionRepository interface {
	// Find checks whether the HMAC-SHA256 address hash is suppressed (O-3 GET).
	Find(ctx context.Context, tx pgcommon.Tx, addressHash []byte) (domain.SuppressionResult, error)

	// Remove deletes the suppression row; no-op when not found (O-3 DELETE).
	Remove(ctx context.Context, tx pgcommon.Tx, addressHash []byte) error
}
