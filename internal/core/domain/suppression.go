package domain

import "time"

// SuppressionResult is returned by the suppression Find operation (O-3 GET).
// The address hash is always computed by notification-common/pkg/addr.Hasher;
// the plaintext email address never reaches the database (ES-2).
type SuppressionResult struct {
	Suppressed bool
	Reason     string    // "hard_bounce", "complaint", "operator"
	CreatedAt  time.Time // zero when Suppressed is false
}
