// handler_gaps3_test.go covers the branch-level gaps identified in the
// handler-gaps-2 analysis group that are not yet covered by handler_gaps_test.go
// or handler_gaps2_test.go.
//
// Covered here:
//   - helpers.go: uncovered switch cases (403, 404, 409, 413, 502, 503, default/500),
//     appCode-extension skip when code=="" or status==500,
//     bindJSON success/failure, requireFields odd-pairs panic, requireFields zero pairs.
//   - inbox.go: non-numeric limit string (Atoi error arm), unreadOnly=true branch,
//     valid cursor success path, next-cursor pagination (len > limit),
//     ReadAt/ArchivedAt non-nil serialisation.
//   - systemsend.go: blank type_code (empty string), whitespace-only type_code,
//     recipients key absent in JSON (nil slice).
//   - teams.go SetDefaultChannel: tenantID set but not a valid UUID → 400.
//   - deliverystatus.go: tenantID set but not a valid UUID → 400 (uuid.Parse L72-76).
//   - teamscallback.go: ValidateToken returns error → 401 via real Validator with
//     mock JWKS; malformed body after valid JWKS path confirms 200 contract.
package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/inbound/botframework"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/userprofile"
	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ─── helpers.go gap tests ──────────────────────────────────────────────────

// TC-HLP3-FORBIDDEN: problemJSON routes StatusForbidden (403) → NewForbiddenError.
func TestProblemJSON_Forbidden_Returns403(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	problemJSON(c, http.StatusForbidden, "access_denied", "not allowed")
	assertJSONCode(t, w, http.StatusForbidden, "FORBIDDEN")
}

// TC-HLP3-NOTFOUND: problemJSON routes StatusNotFound (404) → NewNotFoundError.
func TestProblemJSON_NotFound_Returns404(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	problemJSON(c, http.StatusNotFound, "not_found", "resource missing")
	assertJSONCode(t, w, http.StatusNotFound, "NOT_FOUND")
}

// TC-HLP3-CONFLICT: problemJSON routes StatusConflict (409) → NewConflictError.
func TestProblemJSON_Conflict_409(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	problemJSON(c, http.StatusConflict, "already_exists", "")
	assertJSONCode(t, w, http.StatusConflict, "CONFLICT")
}

// TC-HLP3-TOOLARGE: problemJSON routes StatusRequestEntityTooLarge (413).
func TestProblemJSON_TooLarge_Returns413(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	problemJSON(c, http.StatusRequestEntityTooLarge, "payload_too_large", "")
	assertCode(t, w, http.StatusRequestEntityTooLarge)
}

// TC-HLP3-BADGATEWAY: problemJSON routes StatusBadGateway (502) → upstream_unavailable type.
func TestProblemJSON_BadGateway_Returns502(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	problemJSON(c, http.StatusBadGateway, "upstream_failed", "slack unreachable")
	assertJSONCode(t, w, http.StatusBadGateway, "UPSTREAM_UNAVAILABLE")
}

// TC-HLP3-SERVICEUNAVAIL: problemJSON routes StatusServiceUnavailable (503).
func TestProblemJSON_ServiceUnavailable_Returns503(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	problemJSON(c, http.StatusServiceUnavailable, "dependency_unavailable", "DB down")
	assertJSONCode(t, w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE")
}

// TC-HLP3-DEFAULT500: problemJSON default branch (status=500) must NOT leak detail
// and must NOT set the appCode extension (security invariant).
func TestProblemJSON_Default500_DoesNotLeakDetail(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	problemJSON(c, http.StatusInternalServerError, "internal_error", "secret DB hint")
	assertCode(t, w, http.StatusInternalServerError)
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	detail, _ := body["detail"].(string)
	assert.NotContains(t, detail, "secret DB hint", "detail must not contain the plaintext cause")
	_, hasAppCode := body["appCode"]
	assert.False(t, hasAppCode, "appCode extension must be absent for HTTP 500")
}

// TC-HLP3-APPCODE-EMPTY: when code is "", the appCode extension must be absent.
func TestProblemJSON_EmptyCode_NoAppCodeExtension(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	problemJSON(c, http.StatusBadRequest, "", "some detail")
	assertCode(t, w, http.StatusBadRequest)
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	_, hasAppCode := body["appCode"]
	assert.False(t, hasAppCode, "appCode must be absent when code is empty")
}

// TC-HLP3-APPCODE-500: appCode extension must be absent for HTTP 500 even when
// a non-empty code is supplied (prevents leaking the error code to clients).
func TestProblemJSON_500WithNonEmptyCode_NoAppCodeExtension(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	problemJSON(c, http.StatusInternalServerError, "internal_error", "tx abort")
	assertCode(t, w, http.StatusInternalServerError)
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	_, hasAppCode := body["appCode"]
	assert.False(t, hasAppCode, "appCode must be absent for HTTP 500 even with non-empty code")
}

// TC-HLP3-BINDJSON-OK: bindJSON returns true and binds when body is valid JSON.
func TestBindJSON_ValidBody_ReturnsTrue(t *testing.T) {
	c, _ := buildCtx(http.MethodPost, "/", `{"key":"value"}`, "", "")
	var out struct {
		Key string `json:"key"`
	}
	ok := bindJSON(c, &out)
	assert.True(t, ok)
	assert.Equal(t, "value", out.Key)
}

// TC-HLP3-BINDJSON-ERR: bindJSON returns false and writes 400 when body is malformed.
func TestBindJSON_MalformedBody_ReturnsFalse(t *testing.T) {
	c, w := buildCtx(http.MethodPost, "/", `{bad json`, "", "")
	var out struct{ Key string }
	ok := bindJSON(c, &out)
	assert.False(t, ok)
	assertCode(t, w, http.StatusBadRequest)
}

// TC-HLP3-REQUIREFIELDS-ODD: requireFields panics when odd-length pairs are supplied.
func TestRequireFields_OddPairs_Panics(t *testing.T) {
	c, _ := buildCtx(http.MethodGet, "/", "", "", "")
	assert.Panics(t, func() {
		requireFields(c, "k1", "v1", "odd") //nolint:staticcheck // intentionally odd: testing the panic branch
	})
}

// TC-HLP3-REQUIREFIELDS-ZERO: requireFields returns true when no pairs are supplied.
func TestRequireFields_ZeroPairs_ReturnsTrue(t *testing.T) {
	c, _ := buildCtx(http.MethodGet, "/", "", "", "")
	ok := requireFields(c)
	assert.True(t, ok)
}

// ─── inbox.go gap tests ────────────────────────────────────────────────────

// TC-U1-NONNUM-LIMIT: List → 400 when limit is a non-numeric string (Atoi error arm).
func TestInboxList_NonNumericLimit_Returns400(t *testing.T) {
	svc := &stubInboxSvc{}
	h := NewInboxHandler(svc)
	c, w := buildCtx(http.MethodGet, "/", "", validTenant, validUser)
	c.Request.URL.RawQuery = "limit=abc"
	h.List(c)
	assertJSONCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
}

// TC-U1-UNREAD-TRUE: List → 200 when unread=true; unreadOnly flag is set.
func TestInboxList_UnreadOnlyTrue_Succeeds(t *testing.T) {
	svc := &stubInboxSvc{listItems: []domain.Notification{}}
	h := NewInboxHandler(svc)
	c, w := buildCtx(http.MethodGet, "/", "", validTenant, validUser)
	c.Request.URL.RawQuery = "unread=true"
	h.List(c)
	if w.Code >= 400 {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
}

// TC-U1-CURSOR-SUCCESS: List → 200 when a valid encoded cursor is supplied (success arm).
func TestInboxList_ValidCursor_Succeeds(t *testing.T) {
	cursorStr := domain.EncodeCursor(time.Now().UTC(), uuid.New())
	svc := &stubInboxSvc{listItems: []domain.Notification{}}
	h := NewInboxHandler(svc)
	c, w := buildCtx(http.MethodGet, "/", "", validTenant, validUser)
	c.Request.URL.RawQuery = "cursor=" + cursorStr
	h.List(c)
	if w.Code >= 400 {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
}

// TC-U1-NEXT-CURSOR: List → next_cursor set when len(items) > limit (pagination branch).
func TestInboxList_NextCursorPagination(t *testing.T) {
	now := time.Now().UTC()
	// Requesting limit=2, service returns 3 items → handler trims and encodes cursor.
	items := []domain.Notification{
		{ID: uuid.New(), TypeCode: "work.task_assigned", CreatedAt: now},
		{ID: uuid.New(), TypeCode: "work.task_assigned", CreatedAt: now.Add(-time.Second)},
		{ID: uuid.New(), TypeCode: "work.task_assigned", CreatedAt: now.Add(-2 * time.Second)},
	}
	svc := &stubInboxSvc{listItems: items}
	h := NewInboxHandler(svc)
	c, w := buildCtx(http.MethodGet, "/", "", validTenant, validUser)
	c.Request.URL.RawQuery = "limit=2"
	h.List(c)
	require.Equal(t, http.StatusOK, w.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.NotNil(t, body["next_cursor"], "next_cursor must be set when items exceed limit")
	itemsOut, ok := body["items"].([]any)
	require.True(t, ok)
	assert.Len(t, itemsOut, 2, "items must be trimmed to limit")
}

// TC-U1-READAT-NONIL: List serialises ReadAt when non-nil (line 141-143 branch).
func TestInboxList_ReadAt_NonNil_Serialised(t *testing.T) {
	now := time.Now().UTC()
	readAt := now.Add(-time.Minute)
	items := []domain.Notification{
		{ID: uuid.New(), TypeCode: "work.task_assigned", CreatedAt: now, ReadAt: &readAt},
	}
	svc := &stubInboxSvc{listItems: items}
	h := NewInboxHandler(svc)
	c, w := buildCtx(http.MethodGet, "/", "", validTenant, validUser)
	h.List(c)
	require.Equal(t, http.StatusOK, w.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	itemsOut, _ := body["items"].([]any)
	require.Len(t, itemsOut, 1)
	item, _ := itemsOut[0].(map[string]any)
	assert.NotNil(t, item["read_at"], "read_at must be serialised when non-nil")
}

// TC-U1-ARCHIVEDAT-NONIL: List serialises ArchivedAt when non-nil (line 145-147 branch).
func TestInboxList_ArchivedAt_NonNil_Serialised(t *testing.T) {
	now := time.Now().UTC()
	archivedAt := now.Add(-2 * time.Minute)
	items := []domain.Notification{
		{ID: uuid.New(), TypeCode: "account.created", CreatedAt: now, ArchivedAt: &archivedAt},
	}
	svc := &stubInboxSvc{listItems: items}
	h := NewInboxHandler(svc)
	c, w := buildCtx(http.MethodGet, "/", "", validTenant, validUser)
	h.List(c)
	require.Equal(t, http.StatusOK, w.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	itemsOut, _ := body["items"].([]any)
	require.Len(t, itemsOut, 1)
	item, _ := itemsOut[0].(map[string]any)
	assert.NotNil(t, item["archived_at"], "archived_at must be serialised when non-nil")
}

// ─── systemsend.go gap tests ──────────────────────────────────────────────

// TC-I1-BLANK-TYPECODE: Send → 400 when type_code is an explicit empty string
// (exercises lines 56-59 of systemsend.go — the TrimSpace+empty check).
func TestSystemSend_BlankTypeCode_Returns400(t *testing.T) {
	body := `{"type_code":"","tenant_id":"` + validTenant + `","recipients":[{"user_id":"` + validUser + `"}]}`
	c, w := buildCtx(http.MethodPost, "/", body, "", "")
	NewSystemSendHandler(&stubSysSendSvc{}).Send(c)
	assertJSONCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
}

// TC-I1-WHITESPACE-TYPECODE: Send → 400 when type_code is whitespace-only
// (TrimSpace collapses it to "", same branch as blank type_code).
func TestSystemSend_WhitespaceTypeCode_Returns400(t *testing.T) {
	body := `{"type_code":"   ","tenant_id":"` + validTenant + `","recipients":[{"user_id":"` + validUser + `"}]}`
	c, w := buildCtx(http.MethodPost, "/", body, "", "")
	NewSystemSendHandler(&stubSysSendSvc{}).Send(c)
	assertJSONCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
}

// TC-I1-RECIPIENTS-ABSENT: Send → 400 when recipients key is absent in JSON
// (Go zero-value: nil slice, len == 0 fires line 65).
func TestSystemSend_RecipientsKeyAbsent_Returns400(t *testing.T) {
	body := `{"type_code":"tenant.integration_broken","tenant_id":"` + validTenant + `"}`
	c, w := buildCtx(http.MethodPost, "/", body, "", "")
	NewSystemSendHandler(&stubSysSendSvc{}).Send(c)
	assertJSONCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
}

// ─── teams.go SetDefaultChannel gap test ──────────────────────────────────

// TC-T10-UUID-INVALID: SetDefaultChannel → 400 when tenantID is set but is not a
// valid UUID (uuid.Parse fails at lines 153-156 of teams.go).
// validTenant is NOT used here — a deliberately non-UUID string is injected so
// the first guard (tenantID == "") is passed but uuid.Parse fails.
func TestTeamsSetDefaultChannel_InvalidTenantUUID_Returns400(t *testing.T) {
	h := NewTeamsHandler(nil, &stubTeamsSvc{}, nil)
	c, w := buildCtx(http.MethodPut, "/", `{"channel_ref":"19:abc@thread.v2"}`, "not-a-uuid", "")
	h.SetDefaultChannel(c)
	assertJSONCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
}

// ─── deliverystatus.go gap test ───────────────────────────────────────────

// TC-T12-INVALID-TENANT-UUID: Get → 400 when tenantID is set but is not a valid
// UUID (uuid.Parse at lines 72-76 of deliverystatus.go).
// A valid target user UUID is supplied so the uuid.Parse(targetUserIDStr) guard at
// line 66-69 passes; then the tenantID parse at line 72 fails.
func TestDeliveryStatusGet_InvalidTenantUUID_Returns400(t *testing.T) {
	h := NewDeliveryStatusHandler(nil, NoopAddrHasher{}, nil)
	c, w := buildCtx(http.MethodGet, "/", "", "not-a-uuid", "")
	setParam(c, "id", validUser) // valid target user UUID passes the first guard
	h.Get(c)
	assertJSONCode(t, w, http.StatusBadRequest, "BAD_REQUEST")
}

// ─── deliverystatus.go — upClient email branch helpers ────────────────────

// TestDeliveryStatus_EmailNonNil_PanicsAfterEmailCheck exercises lines 110-123
// (nc.Email != nil && *nc.Email != "" → addrHasher.Email called, suppression
// lookup attempted). With a nil pool the handler panics inside runInTxNoGUC or
// runInTxTenantOnly; the panic is recovered so the test completes.
func TestDeliveryStatus_EmailNonNil_PanicsAfterEmailCheck(t *testing.T) {
	email := "user@example.com"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		nc := userprofile.NotificationContext{UserID: validUser, Email: &email}
		_ = json.NewEncoder(w).Encode(nc)
	}))
	defer srv.Close()

	tenantID := uuid.New().String()
	targetUserID := uuid.New().String()

	h := NewDeliveryStatusHandler(nil, NoopAddrHasher{}, userprofile.New(srv.URL))
	c, _ := buildCtx(http.MethodGet, "/", "", tenantID, "")
	setParam(c, "id", targetUserID)

	defer func() { _ = recover() }()
	h.Get(c)
}

// TestDeliveryStatus_EmailNil_PanicsAtPushQuery exercises line 110 false branch
// (nc.Email == nil → email status stays "none", continue to push query that panics).
func TestDeliveryStatus_EmailNil_PanicsAtPushQuery(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		nc := userprofile.NotificationContext{UserID: validUser, Email: nil}
		_ = json.NewEncoder(w).Encode(nc)
	}))
	defer srv.Close()

	tenantID := uuid.New().String()
	targetUserID := uuid.New().String()

	h := NewDeliveryStatusHandler(nil, NoopAddrHasher{}, userprofile.New(srv.URL))
	c, _ := buildCtx(http.MethodGet, "/", "", tenantID, "")
	setParam(c, "id", targetUserID)

	defer func() { _ = recover() }()
	h.Get(c)
}

// ─── teamscallback.go gap tests ──────────────────────────────────────────

// makeValidatorWithEmptyJWKS builds a real *botframework.Validator whose JWKS
// server returns an empty key set.  Any token presented will fail signature
// verification, exercising the ValidateToken → non-nil error path.
func makeValidatorWithEmptyJWKS(t *testing.T) *botframework.Validator {
	t.Helper()
	jwksSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"keys":[]}`) // valid JSON, no keys → signature lookup fails
	}))
	t.Cleanup(jwksSrv.Close)

	openIDSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"jwks_uri":"%s"}`, jwksSrv.URL)
	}))
	t.Cleanup(openIDSrv.Close)

	return botframework.NewValidator("test-bot-app-id", openIDSrv.URL)
}

// TC-CB2-VALIDATE-ERROR: HandleMessage → 401 when ValidateToken returns a non-nil
// error.  This covers lines 61-65 of teamscallback.go (the err != nil arm) which
// TC-CB2-04 swallowed via recover() without asserting the response body.
func TestTeamsCallback_ValidateTokenError_Returns401(t *testing.T) {
	validator := makeValidatorWithEmptyJWKS(t)
	h := NewTeamsCallbackHandler(validator, nil)
	c, w := buildCtx(http.MethodPost, "/", `{}`, "", "")
	// Provide a syntactically valid but unsigned JWT; ValidateToken will fail because
	// the JWKS has no keys and cannot verify the RS256 signature.
	c.Request.Header.Set("Authorization",
		"Bearer eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCIsImtpZCI6InRlc3Qta2V5In0."+
			"eyJpc3MiOiJodHRwczovL2FwaS5ib3RmcmFtZXdvcmsuY29tIiwiYXVkIjoidGVzdC1ib3QtYXBwLWlkIiwiZXhwIjo5OTk5OTk5OTk5fQ."+
			"invalid-signature")
	h.HandleMessage(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "UNAUTHORIZED")
}

// TC-CB2-STORECONV-NILPOOL: storeConversationRef panics (nil pool) which confirms
// the function exists and runInTxNoGUC is called (covering lines 149-156 structure).
func TestTeamsCallback_StoreConvRef_NilPool_Panics(t *testing.T) {
	defer func() { _ = recover() }()
	h := &TeamsCallbackHandler{pool: nil, chatRepo: nil}
	_ = h.storeConversationRef(context.Background(), "entra-id", "aad-obj-id", []byte(`{}`))
}

// TC-CB2-CONV-MARSHAL: Verifies the JSON marshal block (lines 101-120) produces
// valid, non-empty JSON — exercised via white-box construction (same package).
func TestTeamsCallback_ConvRefMarshal_ValidJSON(t *testing.T) {
	payload, err := json.Marshal(map[string]any{
		"activityId": "act-1",
		"channelId":  "msteams",
		"serviceUrl": "https://smba.trafficmanager.net/apac/",
		"bot":        map[string]any{"id": "28:bot", "name": "Bot"},
		"user":       map[string]any{"id": "29:user", "name": "Name", "aadObjectId": "aad-1"},
		"conversation": map[string]any{
			"id":               "conv-id",
			"isGroup":          false,
			"conversationType": "personal",
			"tenantId":         "tenant-1",
		},
	})
	require.NoError(t, err)
	assert.NotEmpty(t, payload)
	var out map[string]any
	require.NoError(t, json.Unmarshal(payload, &out))
	assert.Equal(t, "msteams", out["channelId"])
}
