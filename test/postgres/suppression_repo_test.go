//go:build postgres

// suppression_repo_test.go — SuppressionRepo integration tests (O-3).
// Tests the SECURITY DEFINER function path for email suppression management.
package postgres_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/postgres"
	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// hashEmail computes HMAC-SHA256 of an email address (mirrors addr.Hasher).
func hashEmail(email, key string) []byte {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(email))
	return mac.Sum(nil)
}

// seedSuppression inserts a suppression row via rawPool (superuser, bypasses RLS).
func seedSuppression(t testing.TB, rawPool *pgxpool.Pool, addressHash []byte, reason string) {
	t.Helper()
	ctx := context.Background()
	_, err := rawPool.Exec(ctx,
		`INSERT INTO email_suppressions (address_hash, reason, created_at) VALUES ($1, $2, now())
		 ON CONFLICT (address_hash) DO NOTHING`,
		addressHash, reason)
	require.NoError(t, err)
}

// O-3-DB-01: Find returns suppressed=true when hash exists
func TestSuppressionRepo_Find_ReturnsSuppressed(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.SuppressionRepo{}

	const hmacKey = "test-hmac-key-for-suppression-tests"
	hash := hashEmail("bounce@example.com", hmacKey)
	seedSuppression(t, rawPool, hash, "hard_bounce")

	var result domain.SuppressionResult
	err := pgcommon.RunInTx(context.Background(), appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		result, e = r.Find(ctx, tx, hash)
		return e
	})
	require.NoError(t, err)
	assert.True(t, result.Suppressed, "Find must return Suppressed=true")
	assert.Equal(t, "hard_bounce", result.Reason)
}

// O-3-DB-02: Find returns suppressed=false when hash absent
func TestSuppressionRepo_Find_ReturnsNotSuppressed(t *testing.T) {
	t.Parallel()
	appPool, _ := setupTestDB(t)
	r := &repo.SuppressionRepo{}

	const hmacKey = "test-hmac-key-for-suppression-tests"
	hash := hashEmail("clean@example.com", hmacKey)

	var result domain.SuppressionResult
	err := pgcommon.RunInTx(context.Background(), appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		result, e = r.Find(ctx, tx, hash)
		return e
	})
	require.NoError(t, err)
	assert.False(t, result.Suppressed)
}

// O-3-DB-03: Remove deletes existing suppression
func TestSuppressionRepo_Remove_DeletesSuppression(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.SuppressionRepo{}

	const hmacKey = "test-hmac-key-for-suppression-tests"
	hash := hashEmail("remove@example.com", hmacKey)
	seedSuppression(t, rawPool, hash, "complaint")

	// Remove
	err := pgcommon.RunInTx(context.Background(), appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return r.Remove(ctx, tx, hash)
	})
	require.NoError(t, err)

	// Verify gone
	var result domain.SuppressionResult
	_ = pgcommon.RunInTx(context.Background(), appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		result, e = r.Find(ctx, tx, hash)
		return e
	})
	assert.False(t, result.Suppressed, "removal must delete the suppression")
}

// O-3-DB-04: Remove on absent hash → idempotent (no error)
func TestSuppressionRepo_Remove_AbsentHash_NoError(t *testing.T) {
	t.Parallel()
	appPool, _ := setupTestDB(t)
	r := &repo.SuppressionRepo{}

	const hmacKey = "test-hmac-key-for-suppression-tests"
	hash := hashEmail("notexist@example.com", hmacKey)

	err := pgcommon.RunInTx(context.Background(), appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return r.Remove(ctx, tx, hash)
	})
	assert.NoError(t, err, "Remove on absent hash must be idempotent")
}
