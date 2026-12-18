package service

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ─── helpers ──────────────────────────────────────────────────────────────────

// makeValidSignature computes the Slack HMAC-SHA256 signature for the given
// timestamp and body using the provided signing secret.
func makeValidSignature(signingSecret, timestamp, rawBody string) string {
	msg := fmt.Sprintf("v0:%s:%s", timestamp, rawBody)
	mac := hmac.New(sha256.New, []byte(signingSecret))
	mac.Write([]byte(msg))
	return "v0=" + hex.EncodeToString(mac.Sum(nil))
}

// newSlackServiceForTest builds a SlackService with only the signing secret set
// (the pool, redis, openBao, etc. are nil — not needed for VerifySignature).
func newSlackServiceForTest(signingSecret string) *SlackService {
	return &SlackService{
		cfg: SlackConfig{
			SigningSecret: signingSecret,
		},
	}
}

// ─── VerifySignature ──────────────────────────────────────────────────────────

func TestVerifySignature_Valid_ReturnsNil(t *testing.T) {
	secret := "test-signing-secret"
	svc := newSlackServiceForTest(secret)

	timestamp := fmt.Sprintf("%d", time.Now().Unix())
	body := `{"type":"url_verification","challenge":"abc123"}`
	sig := makeValidSignature(secret, timestamp, body)

	err := svc.VerifySignature(timestamp, body, sig)
	require.NoError(t, err)
}

func TestVerifySignature_OldTimestamp_ReturnsRequestTooOld(t *testing.T) {
	secret := "test-signing-secret"
	svc := newSlackServiceForTest(secret)

	// 400 seconds ago — outside the 300 s window.
	oldTimestamp := fmt.Sprintf("%d", time.Now().Unix()-400)
	body := "some-body"
	sig := makeValidSignature(secret, oldTimestamp, body)

	err := svc.VerifySignature(oldTimestamp, body, sig)
	require.Error(t, err)
	assert.Equal(t, "request_too_old", err.Error())
}

func TestVerifySignature_FutureTimestampTooFar_ReturnsRequestTooOld(t *testing.T) {
	secret := "test-signing-secret"
	svc := newSlackServiceForTest(secret)

	// 400 seconds in the future — abs value > 300.
	futureTimestamp := fmt.Sprintf("%d", time.Now().Unix()+400)
	body := "some-body"
	sig := makeValidSignature(secret, futureTimestamp, body)

	err := svc.VerifySignature(futureTimestamp, body, sig)
	require.Error(t, err)
	assert.Equal(t, "request_too_old", err.Error())
}

func TestVerifySignature_InvalidSignature_ReturnsInvalidSignature(t *testing.T) {
	secret := "test-signing-secret"
	svc := newSlackServiceForTest(secret)

	timestamp := fmt.Sprintf("%d", time.Now().Unix())
	body := `{"type":"app_mention"}`
	wrongSig := "v0=deadbeef00000000000000000000000000000000000000000000000000000000"

	err := svc.VerifySignature(timestamp, body, wrongSig)
	require.Error(t, err)
	assert.Equal(t, "invalid_signature", err.Error())
}

func TestVerifySignature_NonNumericTimestamp_ReturnsRequestTooOld(t *testing.T) {
	secret := "test-signing-secret"
	svc := newSlackServiceForTest(secret)

	err := svc.VerifySignature("not-a-number", "body", "v0=sig")
	require.Error(t, err)
	assert.Equal(t, "request_too_old", err.Error())
}

func TestVerifySignature_TimestampAtEdgeOfWindow_Valid(t *testing.T) {
	secret := "test-signing-secret"
	svc := newSlackServiceForTest(secret)

	// Exactly 299 seconds ago — within the 300 s window.
	timestamp := fmt.Sprintf("%d", time.Now().Unix()-299)
	body := "edge-body"
	sig := makeValidSignature(secret, timestamp, body)

	err := svc.VerifySignature(timestamp, body, sig)
	require.NoError(t, err)
}

// ─── abs ─────────────────────────────────────────────────────────────────────

func TestAbs_Positive(t *testing.T) {
	assert.Equal(t, int64(5), abs(5))
}

func TestAbs_Negative(t *testing.T) {
	assert.Equal(t, int64(5), abs(-5))
}

func TestAbs_Zero(t *testing.T) {
	assert.Equal(t, int64(0), abs(0))
}

func TestAbs_LargeNegative(t *testing.T) {
	assert.Equal(t, int64(1000000), abs(-1000000))
}

// ─── parseTenantUser ─────────────────────────────────────────────────────────

func TestParseTenantUser_ValidInput(t *testing.T) {
	tenantID, userID, ok := parseTenantUser("tenant-id:user-id")
	assert.True(t, ok)
	assert.Equal(t, "tenant-id", tenantID)
	assert.Equal(t, "user-id", userID)
}

func TestParseTenantUser_NoColon_ReturnsFalse(t *testing.T) {
	tenantID, userID, ok := parseTenantUser("nocolon")
	assert.False(t, ok)
	assert.Equal(t, "", tenantID)
	assert.Equal(t, "", userID)
}

func TestParseTenantUser_ColonAtStart_EmptyTenant(t *testing.T) {
	tenantID, userID, ok := parseTenantUser(":b")
	assert.True(t, ok)
	assert.Equal(t, "", tenantID)
	assert.Equal(t, "b", userID)
}

func TestParseTenantUser_MultipleColons_SplitsOnFirst(t *testing.T) {
	tenantID, userID, ok := parseTenantUser("a:b:c")
	assert.True(t, ok)
	assert.Equal(t, "a", tenantID)
	assert.Equal(t, "b:c", userID)
}

func TestParseTenantUser_ColonAtEnd_EmptyUser(t *testing.T) {
	tenantID, userID, ok := parseTenantUser("tenant:")
	assert.True(t, ok)
	assert.Equal(t, "tenant", tenantID)
	assert.Equal(t, "", userID)
}

func TestParseTenantUser_UUIDs(t *testing.T) {
	raw := "11223344-5566-7788-9900-aabbccddeeff:ffffffff-ffff-ffff-ffff-ffffffffffff"
	tenantID, userID, ok := parseTenantUser(raw)
	assert.True(t, ok)
	assert.Equal(t, "11223344-5566-7788-9900-aabbccddeeff", tenantID)
	assert.Equal(t, "ffffffff-ffff-ffff-ffff-ffffffffffff", userID)
}
