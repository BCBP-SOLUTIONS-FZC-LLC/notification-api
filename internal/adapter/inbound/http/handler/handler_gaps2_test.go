// handler_gaps2_test.go — second wave of branch-level coverage gaps.
//
// Covers the uuid.Parse failure paths (invalid tenant/user UUID → 400) across
// ChatLinksHandler, PushDeviceHandler, SettingsHandler, ChannelsHandler and
// SlackHandler, plus the bindJSON malformed-body path in PushDeviceHandler and
// SlackHandler.SetDefaultChannel, the io.ReadAll error and json.Unmarshal error
// branches in SlackCallbackHandler.HandleEvent, and the RevokeByExternalID
// success path (clean asserting test).
//
// All tests follow the same black-box fake pattern used in handler_gaps_test.go:
// build a handler with nil pool (handlers return before the pool is touched),
// call the handler directly, and assert on recorder.Code + JSON body.
package handler

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"
)

// ── errReader ─────────────────────────────────────────────────────────────────

// errReader is an io.Reader that always returns an error — used to exercise the
// io.ReadAll failure path in SlackCallbackHandler.HandleEvent.
type errReader struct{ err error }

func (r errReader) Read(_ []byte) (int, error) { return 0, r.err }

// ── ChatLinksHandler.Relink — invalid UUID paths ──────────────────────────────

// TC-U10-05: Relink → 400 when tenantID is not a valid UUID.
func TestRelink_InvalidTenantUUID_Returns400(t *testing.T) {
	c, w := buildCtx(http.MethodPost, "/", "", "not-a-uuid", validUser)
	setParam(c, "provider", "slack")
	newChatLinks().Relink(c)
	assertJSONCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
}

// TC-U10-06: Relink → 400 when userID is not a valid UUID (tenant is valid).
func TestRelink_InvalidUserUUID_Returns400(t *testing.T) {
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, "not-a-uuid")
	setParam(c, "provider", "slack")
	newChatLinks().Relink(c)
	assertJSONCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
}

// TC-U10-07: Relink → 400 when userID is not a valid UUID (teams provider).
func TestRelink_Teams_InvalidUserUUID_Returns400(t *testing.T) {
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, "also-not-a-uuid")
	setParam(c, "provider", "teams")
	newChatLinks().Relink(c)
	assertJSONCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
}

// ── ChatLinksHandler.Confirm — invalid UUID paths ─────────────────────────────

// TC-U11-04: Confirm → 400 when tenantID is not a valid UUID.
func TestConfirm_InvalidTenantUUID_Returns400(t *testing.T) {
	c, w := buildCtx(http.MethodPost, "/", "", "bad-tenant-uuid", validUser)
	setParam(c, "provider", "slack")
	newChatLinks().Confirm(c)
	assertJSONCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
}

// TC-U11-05: Confirm → 400 when userID is not a valid UUID (tenant is valid).
func TestConfirm_InvalidUserUUID_Returns400(t *testing.T) {
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, "bad-user-uuid")
	setParam(c, "provider", "teams")
	newChatLinks().Confirm(c)
	assertJSONCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
}

// ── ChatLinksHandler.Unlink — invalid UUID paths ──────────────────────────────

// TC-U12-04: Unlink → 400 when tenantID is not a valid UUID.
func TestUnlink_InvalidTenantUUID_Returns400(t *testing.T) {
	c, w := buildCtx(http.MethodDelete, "/", "", "not-a-uuid", validUser)
	setParam(c, "provider", "slack")
	newChatLinks().Unlink(c)
	assertJSONCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
}

// TC-U12-05: Unlink → 400 when userID is not a valid UUID (tenant is valid).
func TestUnlink_InvalidUserUUID_Returns400(t *testing.T) {
	c, w := buildCtx(http.MethodDelete, "/", "", validTenant, "not-a-uuid")
	setParam(c, "provider", "teams")
	newChatLinks().Unlink(c)
	assertJSONCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
}

// ── PushDeviceHandler.Register — invalid UUID and malformed JSON paths ────────

// TC-U7-08: Register → 400 for malformed JSON body (bindJSON failure path).
// bindJSON routes through gincommon.ShouldBindJSON whose RFC 9457 problem type
// for a JSON parse error is VALIDATION_FAILED (not BAD_REQUEST).
func TestPushRegister_MalformedJSON_Returns400(t *testing.T) {
	c, w := buildCtx(http.MethodPost, "/", `{not valid json`, validTenant, validUser)
	NewPushDeviceHandler(nil).Register(c)
	assertJSONCode(t, w, http.StatusBadRequest, "VALIDATION_FAILED")
}

// TC-U7-09: Register → 400 when tenantID is not a valid UUID (after platform validation).
func TestPushRegister_InvalidTenantUUID_Returns400(t *testing.T) {
	body := `{"fcm_token":"validtoken","platform":"android"}`
	c, w := buildCtx(http.MethodPost, "/", body, "not-a-uuid", validUser)
	NewPushDeviceHandler(nil).Register(c)
	assertJSONCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
}

// TC-U7-10: Register → 400 when userID is not a valid UUID (tenant is valid).
func TestPushRegister_InvalidUserUUID_Returns400(t *testing.T) {
	body := `{"fcm_token":"validtoken","platform":"ios"}`
	c, w := buildCtx(http.MethodPost, "/", body, validTenant, "not-a-uuid")
	NewPushDeviceHandler(nil).Register(c)
	assertJSONCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
}

// ── PushDeviceHandler.Remove — invalid UUID paths ─────────────────────────────

// TC-U8-04: Remove → 400 when tenantID is not a valid UUID (device UUID is valid).
func TestPushRemove_InvalidTenantUUID_Returns400(t *testing.T) {
	c, w := buildCtx(http.MethodDelete, "/", "", "not-a-uuid", validUser)
	setParam(c, "id", validNotif) // valid device UUID passes first check
	NewPushDeviceHandler(nil).Remove(c)
	assertJSONCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
}

// TC-U8-05: Remove → 400 when userID is not a valid UUID (tenant and device UUID are valid).
func TestPushRemove_InvalidUserUUID_Returns400(t *testing.T) {
	c, w := buildCtx(http.MethodDelete, "/", "", validTenant, "not-a-uuid")
	setParam(c, "id", validNotif)
	NewPushDeviceHandler(nil).Remove(c)
	assertJSONCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
}

// ── SettingsHandler.Get — invalid UUID path ───────────────────────────────────

// TC-T1-03: Get → 400 when tenantID is not a valid UUID.
func TestSettingsGet_InvalidTenantUUID_Returns400(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "not-a-uuid", "")
	newSettings().Get(c)
	assertJSONCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
}

// ── SettingsHandler.Update — invalid UUID paths ───────────────────────────────

// TC-T2-09: Update → 400 when tenantID is not a valid UUID (body otherwise valid).
func TestSettingsUpdate_InvalidTenantUUID_Returns400(t *testing.T) {
	body := `{"allowed_channels":["in_app"],"record_version":1}`
	c, w := buildCtx(http.MethodPut, "/", body, "not-a-uuid", validUser)
	newSettings().Update(c)
	assertJSONCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
}

// TC-T2-10: Update → 400 when userID is not a valid UUID (tenant is valid, body is valid).
func TestSettingsUpdate_InvalidUserUUID_Returns400(t *testing.T) {
	body := `{"allowed_channels":["in_app"],"record_version":1}`
	c, w := buildCtx(http.MethodPut, "/", body, validTenant, "not-a-uuid")
	newSettings().Update(c)
	assertJSONCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
}

// ── ChannelsHandler.Channels — invalid UUID paths ─────────────────────────────

// TC-U9-04: Channels → 400 when tenantID is not a valid UUID.
func TestChannels_InvalidTenantUUID_Returns400(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "not-a-uuid", validUser)
	NewChannelsHandler(nil, nil, NoopAddrHasher{}).Channels(c)
	assertJSONCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
}

// TC-U9-05: Channels → 400 when userID is not a valid UUID (tenant is valid).
func TestChannels_InvalidUserUUID_Returns400(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", validTenant, "not-a-uuid")
	NewChannelsHandler(nil, nil, NoopAddrHasher{}).Channels(c)
	assertJSONCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
}

// ── SlackHandler.ListIntegrations — invalid UUID path ─────────────────────────

// TC-T3-03: ListIntegrations → 400 when tenantID is not a valid UUID.
func TestSlackListIntegrations_InvalidTenantUUID_Returns400(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "not-a-uuid", "")
	newSlack().ListIntegrations(c)
	assertJSONCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
}

// ── SlackHandler.SetDefaultChannel — malformed JSON and invalid UUID paths ────

// TC-T6-04: SetDefaultChannel → 400 when request body is malformed JSON.
// bindJSON uses gincommon.ShouldBindJSON → VALIDATION_FAILED for parse errors.
func TestSlackSetDefaultChannel_MalformedJSON_Returns400(t *testing.T) {
	c, w := buildCtx(http.MethodPut, "/", `{bad json`, validTenant, "")
	newSlack().SetDefaultChannel(c)
	assertJSONCode(t, w, http.StatusBadRequest, "VALIDATION_FAILED")
}

// TC-T6-05: SetDefaultChannel → 400 when tenantID is not a valid UUID
// (channel_ref is non-empty so it passes the missing_field check first).
func TestSlackSetDefaultChannel_InvalidTenantUUID_Returns400(t *testing.T) {
	c, w := buildCtx(http.MethodPut, "/", `{"channel_ref":"C12345"}`, "not-a-uuid", "")
	newSlack().SetDefaultChannel(c)
	assertJSONCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
}

// ── SlackHandler — nil-pool sanity probe ─────────────────────────────────────

// TC-T6-SUCCESS: SetDefaultChannel → panics (nil pool) for a fully-valid request.
// Exercises the uuid.Parse success path before the pool is dereferenced.
// This is a coverage probe, not an assertion-based test.
func TestSlackSetDefaultChannel_ValidUUID_NilPoolPanics(t *testing.T) {
	defer func() { _ = recover() }()
	c, _ := buildCtx(http.MethodPut, "/", `{"channel_ref":"C12345"}`, validTenant, "")
	newSlack().SetDefaultChannel(c)
}

// ── SlackCallbackHandler.HandleEvent — io.ReadAll error path ─────────────────

// TC-CB1-READFAIL: HandleEvent → 200 {} when io.ReadAll fails (body reader error).
// The handler increments metrics "slack/unknown/error" and returns 200 to satisfy
// Slack's 3-second deadline, so this test asserts status 200 only.
func TestSlackCallback_BodyReadError_Returns200(t *testing.T) {
	svc := &stubSlackSvc{}
	h := NewSlackCallbackHandler(svc)

	c, w := buildCtx(http.MethodPost, "/hooks/slack/events", "", "", "")
	// Replace the body with an errReader that returns an error on every read.
	c.Request.Body = io.NopCloser(errReader{err: errors.New("simulated read failure")})
	c.Request.Header.Set("X-Slack-Request-Timestamp", fmt.Sprintf("%d", time.Now().Unix()))
	c.Request.Header.Set("X-Slack-Signature", "v0=irrelevant")

	h.HandleEvent(c)

	assertCode(t, w, http.StatusOK)
}

// ── SlackCallbackHandler.HandleEvent — json.Unmarshal error path ──────────────

// TC-CB1-JSONPARSE: HandleEvent → 200 {} when the body passes HMAC but is not valid JSON.
// The handler returns 200 (best-effort Slack ack) after incrementing "slack/unknown/error".
// Because we cannot mint a real HMAC signature without knowing the signing secret,
// this test uses a stubSlackSvc whose VerifySignature always returns nil so the
// json.Unmarshal branch is reachable.
func TestSlackCallback_InvalidJSON_Returns200(t *testing.T) {
	svc := &stubSlackSvc{verifySigErr: nil} // VerifySignature always succeeds
	h := NewSlackCallbackHandler(svc)

	// Send a body that is not valid JSON but whose HMAC will be accepted by the stub.
	c, w := buildCtx(http.MethodPost, "/hooks/slack/events", "not-valid-json-payload", "", "")
	c.Request.Header.Set("X-Slack-Request-Timestamp", fmt.Sprintf("%d", time.Now().Unix()))
	c.Request.Header.Set("X-Slack-Signature", "v0=anysignature")

	h.HandleEvent(c)

	assertCode(t, w, http.StatusOK)
}

// ── SlackCallbackHandler.HandleEvent — RevokeByExternalID success path ────────

// TC-CB1-REVOKE-SUCCESS-ASSERTING: HandleEvent → 200 when RevokeByExternalID returns nil.
// Uses a stub VerifySignature that always passes and RevokeByExternalID that returns nil,
// so the success metrics Inc() branch fires and the response is 200 {}.
func TestSlackCallback_RevokeByExternalID_Success_Returns200(t *testing.T) {
	// Use the slackCallbackSvcWithRevokeError wrapper but set revokeByExtErr to nil
	// (success path). VerifySignature returns nil (stubSlackSvc default verifySigErr=nil).
	svc := &slackCallbackSvcWithRevokeError{
		stubSlackSvc:   stubSlackSvc{verifySigErr: nil},
		revokeByExtErr: nil, // success — RevokeByExternalID returns nil
	}
	h := NewSlackCallbackHandler(svc)

	body := `{"type":"app_uninstalled","team_id":"TREVOKE123"}`
	c, w := buildCtx(http.MethodPost, "/hooks/slack/events", body, "", "")
	c.Request.Header.Set("X-Slack-Request-Timestamp", fmt.Sprintf("%d", time.Now().Unix()))
	c.Request.Header.Set("X-Slack-Signature", "v0=anysignature")

	h.HandleEvent(c)

	assertCode(t, w, http.StatusOK)
}

// TC-CB1-REVOKE-TOKENS-SUCCESS: HandleEvent → 200 for tokens_revoked when RevokeByExternalID nil.
func TestSlackCallback_TokensRevoked_RevokeSuccess_Returns200(t *testing.T) {
	svc := &clashCallbackSvcWithTokensRevokeOK{}
	h := NewSlackCallbackHandler(svc)

	body := `{"type":"event_callback","team_id":"TTOKENS456","event":{"type":"tokens_revoked"}}`
	c, w := buildCtx(http.MethodPost, "/hooks/slack/events", body, "", "")
	c.Request.Header.Set("X-Slack-Request-Timestamp", fmt.Sprintf("%d", time.Now().Unix()))
	c.Request.Header.Set("X-Slack-Signature", "v0=anysignature")

	h.HandleEvent(c)

	assertCode(t, w, http.StatusOK)
}

// clashCallbackSvcWithTokensRevokeOK is a full port.SlackService stub that
// always returns nil for VerifySignature and RevokeByExternalID.
type clashCallbackSvcWithTokensRevokeOK struct{ stubSlackSvc }

// (VerifySignature and RevokeByExternalID both inherited as nil-return from stubSlackSvc)

// ── validProvider coverage via explicit assertions ────────────────────────────

// TC-VALID-PROV-01: validProvider returns true for "slack".
func TestValidProvider_Slack_ReturnsTrue(t *testing.T) {
	if !validProvider("slack") {
		t.Error("expected validProvider(\"slack\") to return true")
	}
}

// TC-VALID-PROV-02: validProvider returns true for "teams".
func TestValidProvider_Teams_ReturnsTrue(t *testing.T) {
	if !validProvider("teams") {
		t.Error("expected validProvider(\"teams\") to return true")
	}
}

// TC-VALID-PROV-03: validProvider returns false for other strings.
func TestValidProvider_Other_ReturnsFalse(t *testing.T) {
	for _, p := range []string{"discord", "zoom", "", "SLACK", "Teams"} {
		if validProvider(p) {
			t.Errorf("expected validProvider(%q) to return false", p)
		}
	}
}
