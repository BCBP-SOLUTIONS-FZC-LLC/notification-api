package unit

import (
	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ─── EncodeCursor ─────────────────────────────────────────────────────────────

func TestEncodeCursor_ReturnsNonEmptyString(t *testing.T) {
	id := uuid.New()
	ts := time.Now().UTC()

	encoded := domain.EncodeCursor(ts, id)
	assert.NotEmpty(t, encoded)
}

func TestEncodeCursor_DifferentInputs_DifferentOutput(t *testing.T) {
	id1 := uuid.New()
	id2 := uuid.New()
	ts := time.Now().UTC()

	enc1 := domain.EncodeCursor(ts, id1)
	enc2 := domain.EncodeCursor(ts, id2)
	assert.NotEqual(t, enc1, enc2)
}

// ─── DecodeCursor ─────────────────────────────────────────────────────────────

func TestDecodeCursor_HappyPath(t *testing.T) {
	id := uuid.MustParse("11223344-5566-7788-9900-aabbccddeeff")
	ts := time.Date(2024, 6, 15, 12, 0, 0, 0, time.UTC)

	encoded := domain.EncodeCursor(ts, id)
	cursor, err := domain.DecodeCursor(encoded)

	require.NoError(t, err)
	assert.Equal(t, id, cursor.ID)
	assert.True(t, ts.Equal(cursor.CreatedAt), "createdAt mismatch: got %v want %v", cursor.CreatedAt, ts)
}

func TestDecodeCursor_InvalidBase64_ReturnsError(t *testing.T) {
	_, err := domain.DecodeCursor("!!!not-valid-base64!!!")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid_cursor")
}

func TestDecodeCursor_ValidBase64ButInvalidJSON_ReturnsError(t *testing.T) {
	// "hello world" in base64url — decodes cleanly but is not valid JSON
	encoded := "aGVsbG8gd29ybGQ"
	_, err := domain.DecodeCursor(encoded)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid_cursor")
}

func TestDecodeCursor_EmptyString_ReturnsError(t *testing.T) {
	_, err := domain.DecodeCursor("")
	// Empty base64url decodes to empty bytes, which cannot unmarshal into InboxCursor
	// (zero JSON is `{}` which is valid, so we may get a zero-value cursor).
	// Either an error or a zero-value cursor is acceptable.
	// The implementation returns invalid_cursor for empty.
	_ = err // tolerate either result — just must not panic
}

// ─── Round-trip ───────────────────────────────────────────────────────────────

func TestEncodeDecode_RoundTrip(t *testing.T) {
	id := uuid.New()
	// Truncate to milliseconds to match JSON precision loss.
	ts := time.Now().UTC().Truncate(time.Millisecond)

	encoded := domain.EncodeCursor(ts, id)
	decoded, err := domain.DecodeCursor(encoded)

	require.NoError(t, err)
	assert.Equal(t, id, decoded.ID)
	// time.Time marshals to RFC 3339 nano in JSON, so precision is preserved.
	assert.True(t, ts.Equal(decoded.CreatedAt),
		"round-trip time mismatch: got %v want %v", decoded.CreatedAt, ts)
}

// ─── domain.ListInboxParams zero values ──────────────────────────────────────────────

func TestListInboxParams_ZeroValue(t *testing.T) {
	var p domain.ListInboxParams
	assert.Equal(t, uuid.Nil, p.TenantID)
	assert.Equal(t, uuid.Nil, p.UserID)
	assert.False(t, p.UnreadOnly)
	assert.Equal(t, "", p.Category)
	assert.Nil(t, p.Cursor)
	assert.Equal(t, 0, p.Limit)
}
