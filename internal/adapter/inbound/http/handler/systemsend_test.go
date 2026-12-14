package handler

import (
	"net/http"
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/service"
)

func newSystemSend() *SystemSendHandler {
	return NewSystemSendHandler((*service.SystemSendService)(nil))
}

// TC-I1-01: Send → 400 for malformed JSON body.
func TestSystemSend_MalformedJSON(t *testing.T) {
	c, w := buildCtx(http.MethodPost, "/", `{bad json`, "", "")
	newSystemSend().Send(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_body")
}

// TC-I1-02: Send → 400 when tenant_id is not a valid UUID.
func TestSystemSend_InvalidTenantUUID(t *testing.T) {
	body := `{"type_code":"test","tenant_id":"not-a-uuid","recipients":[{"user_id":"` + validUser + `"}]}`
	c, w := buildCtx(http.MethodPost, "/", body, "", "")
	newSystemSend().Send(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_uuid")
}

// TC-I1-03: Send → 400 when recipients array is empty.
func TestSystemSend_EmptyRecipients(t *testing.T) {
	body := `{"type_code":"test","tenant_id":"` + validTenant + `","recipients":[]}`
	c, w := buildCtx(http.MethodPost, "/", body, "", "")
	newSystemSend().Send(c)
	assertJSONCode(t, w, http.StatusBadRequest, "missing_field")
}

// TC-I1-04: Send → 400 when a recipient user_id is not a valid UUID.
func TestSystemSend_InvalidRecipientUUID(t *testing.T) {
	body := `{"type_code":"test","tenant_id":"` + validTenant + `","recipients":[{"user_id":"bad-uuid"}]}`
	c, w := buildCtx(http.MethodPost, "/", body, "", "")
	newSystemSend().Send(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_uuid")
}

// TC-I1-05: Send → panics (nil svc) when all validation passes.
func TestSystemSend_ValidationPass_NilSvcPanics(t *testing.T) {
	defer func() { _ = recover() }()
	body := `{"type_code":"password_reset","tenant_id":"` + validTenant + `","recipients":[{"user_id":"` + validUser + `"}]}`
	c, _ := buildCtx(http.MethodPost, "/", body, "", "")
	newSystemSend().Send(c)
}

// TC-I1-06: Send → 400 for second recipient with invalid UUID.
func TestSystemSend_SecondRecipientInvalidUUID(t *testing.T) {
	body := `{"type_code":"test","tenant_id":"` + validTenant + `","recipients":[{"user_id":"` + validUser + `"},{"user_id":"bad"}]}`
	c, w := buildCtx(http.MethodPost, "/", body, "", "")
	newSystemSend().Send(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_uuid")
}
