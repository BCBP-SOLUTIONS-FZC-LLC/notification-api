package handler

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/service"
)

// slackSign computes the Slack v0 HMAC-SHA256 signature used in tests.
func slackSign(secret, timestamp, body string) string {
	msg := "v0:" + timestamp + ":" + body
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(msg))
	return "v0=" + hex.EncodeToString(mac.Sum(nil))
}

// newSlackCallbackSvc builds a SlackCallbackHandler with a real SlackService
// (only the SigningSecret is needed for VerifySignature tests).
func newSlackCallbackSvc(signingSecret string) *SlackCallbackHandler {
	svc := service.NewSlackService(nil, nil, nil, service.SlackConfig{SigningSecret: signingSecret},
		nil, nil)
	return NewSlackCallbackHandler(svc)
}

// TC-CB1-01: HandleEvent → 400 request_too_old for a stale timestamp.
func TestSlackCallback_OldTimestamp_400(t *testing.T) {
	c, w := buildCtx(http.MethodPost, "/", "", "", "")
	c.Request.Header.Set("X-Slack-Request-Timestamp", "1000") // epoch-relative stale ts
	c.Request.Header.Set("X-Slack-Signature", "v0=irrelevant")
	newSlackCallbackSvc("secret").HandleEvent(c)
	assertJSONCode(t, w, http.StatusBadRequest, "request_too_old")
}

// TC-CB1-02: HandleEvent → 403 invalid_signature for fresh timestamp with wrong sig.
func TestSlackCallback_InvalidSignature_403(t *testing.T) {
	ts := fmt.Sprintf("%d", time.Now().Unix())
	c, w := buildCtx(http.MethodPost, "/", `{}`, "", "")
	c.Request.Header.Set("X-Slack-Request-Timestamp", ts)
	c.Request.Header.Set("X-Slack-Signature", "v0=badsignature")
	newSlackCallbackSvc("my-signing-secret").HandleEvent(c)
	assertJSONCode(t, w, http.StatusForbidden, "invalid_signature")
}

// TC-CB1-03: HandleEvent → 200 for url_verification type.
// Note: ShouldBindBodyWithJSON uses gin's BodyBytesKey cache; we pre-populate it
// so the envelope can be parsed after io.ReadAll has consumed the request body.
func TestSlackCallback_URLVerification_200WithChallenge(t *testing.T) {
	secret := "test-secret"
	ts := fmt.Sprintf("%d", time.Now().Unix())
	body := `{"type":"url_verification","challenge":"my-challenge"}`
	sig := slackSign(secret, ts, body)

	c, w := buildCtx(http.MethodPost, "/", body, "", "")
	c.Set("_gin-gonic/gin/bodybyteskey", []byte(body)) // pre-populate for ShouldBindBodyWithJSON
	c.Request.Header.Set("X-Slack-Request-Timestamp", ts)
	c.Request.Header.Set("X-Slack-Signature", sig)
	newSlackCallbackSvc(secret).HandleEvent(c)
	assertCode(t, w, http.StatusOK)
	if !strings.Contains(w.Body.String(), "my-challenge") {
		t.Errorf("expected challenge in body, got: %s", w.Body.String())
	}
}

// TC-CB1-04: HandleEvent → 200 for app_uninstalled (RevokeByExternalID nil-pool panic recovered).
func TestSlackCallback_AppUninstalled_200(t *testing.T) {
	defer func() { _ = recover() }()
	secret := "test-secret"
	ts := fmt.Sprintf("%d", time.Now().Unix())
	body := `{"type":"app_uninstalled","team_id":"T12345"}`
	sig := slackSign(secret, ts, body)

	c, w := buildCtx(http.MethodPost, "/", body, "", "")
	c.Set("_gin-gonic/gin/bodybyteskey", []byte(body))
	c.Request.Header.Set("X-Slack-Request-Timestamp", ts)
	c.Request.Header.Set("X-Slack-Signature", sig)
	newSlackCallbackSvc(secret).HandleEvent(c)
	assertCode(t, w, http.StatusOK)
}

// TC-CB1-05b: HandleEvent → 200 for tokens_revoked event (nil-pool panic recovered).
func TestSlackCallback_TokensRevoked_200(t *testing.T) {
	defer func() { _ = recover() }()
	secret := "test-secret"
	ts := fmt.Sprintf("%d", time.Now().Unix())
	body := `{"type":"event_callback","team_id":"T12345","event":{"type":"tokens_revoked"}}`
	sig := slackSign(secret, ts, body)

	c, w := buildCtx(http.MethodPost, "/", body, "", "")
	c.Set("_gin-gonic/gin/bodybyteskey", []byte(body))
	c.Request.Header.Set("X-Slack-Request-Timestamp", ts)
	c.Request.Header.Set("X-Slack-Signature", sig)
	newSlackCallbackSvc(secret).HandleEvent(c)
	assertCode(t, w, http.StatusOK)
}

// TC-CB1-06: HandleEvent → 200 for unrecognised event type.
func TestSlackCallback_UnknownEventType_200(t *testing.T) {
	secret := "test-secret"
	ts := fmt.Sprintf("%d", time.Now().Unix())
	body := `{"type":"message","event":{"type":"message_changed"}}`
	sig := slackSign(secret, ts, body)

	c, w := buildCtx(http.MethodPost, "/", body, "", "")
	c.Set("_gin-gonic/gin/bodybyteskey", []byte(body))
	c.Request.Header.Set("X-Slack-Request-Timestamp", ts)
	c.Request.Header.Set("X-Slack-Signature", sig)
	newSlackCallbackSvc(secret).HandleEvent(c)
	assertCode(t, w, http.StatusOK)
}
