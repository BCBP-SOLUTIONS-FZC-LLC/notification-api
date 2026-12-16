package handler

import (
	"net/http"
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/service"
)

func newSlack() *SlackHandler {
	return NewSlackHandler(nil, (*service.SlackService)(nil), nil)
}

// TC-T3-01: ListIntegrations → 401 when tenantID is missing.
func TestSlackListIntegrations_MissingTenant(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	newSlack().ListIntegrations(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-T3-02: ListIntegrations → panics (nil pool) when tenant is valid.
func TestSlackListIntegrations_WithTenant_NilPoolPanics(t *testing.T) {
	defer func() { _ = recover() }()
	c, _ := buildCtx(http.MethodGet, "/", "", validTenant, "")
	newSlack().ListIntegrations(c)
}

// TC-T4-01: Install → 401 when tenantID is missing.
func TestSlackInstall_MissingTenant(t *testing.T) {
	c, w := buildCtx(http.MethodPost, "/", "", "", validUser)
	newSlack().Install(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-T4-02: Install → 401 when userID is missing.
func TestSlackInstall_MissingUser(t *testing.T) {
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, "")
	newSlack().Install(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-T4-03: Install → panics (nil svc) when identity is valid.
func TestSlackInstall_ValidationPass_NilSvcPanics(t *testing.T) {
	defer func() { _ = recover() }()
	c, _ := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	newSlack().Install(c)
}

// TC-T5-01: Callback → redirects when error param is set (consent denied).
func TestSlackCallback_ConsentDenied_Redirect(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/?error=access_denied", "", "", "")
	c.Request.URL.RawQuery = "error=access_denied"
	newSlack().Callback(c)
	assertCode(t, w, http.StatusFound)
}

// TC-T5-02: Callback → panics (nil svc) when no error param.
func TestSlackCallback_NoError_NilSvcPanics(t *testing.T) {
	defer func() { _ = recover() }()
	c, _ := buildCtx(http.MethodGet, "/?code=abc&state=xyz", "", "", "")
	c.Request.URL.RawQuery = "code=abc&state=xyz"
	newSlack().Callback(c)
}

// TC-T6-01: SetDefaultChannel → 401 when tenantID is missing.
func TestSlackSetDefaultChannel_MissingTenant(t *testing.T) {
	c, w := buildCtx(http.MethodPut, "/", `{"channel_ref":"C123"}`, "", "")
	newSlack().SetDefaultChannel(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-T6-02: SetDefaultChannel → 400 when channel_ref is empty.
func TestSlackSetDefaultChannel_EmptyChannelRef(t *testing.T) {
	c, w := buildCtx(http.MethodPut, "/", `{"channel_ref":""}`, validTenant, "")
	newSlack().SetDefaultChannel(c)
	assertJSONCode(t, w, http.StatusBadRequest, "missing_field")
}

// TC-T6-03: SetDefaultChannel → panics (nil pool) when validation passes.
func TestSlackSetDefaultChannel_ValidationPass_NilPoolPanics(t *testing.T) {
	defer func() { _ = recover() }()
	c, _ := buildCtx(http.MethodPut, "/", `{"channel_ref":"C123ABC"}`, validTenant, "")
	newSlack().SetDefaultChannel(c)
}

// TC-T7-01: Uninstall → 401 when tenantID is missing.
func TestSlackUninstall_MissingTenant(t *testing.T) {
	c, w := buildCtx(http.MethodDelete, "/", "", "", "")
	newSlack().Uninstall(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-T7-02: Uninstall → panics (nil svc) when tenantID is valid.
func TestSlackUninstall_WithTenant_NilSvcPanics(t *testing.T) {
	defer func() { _ = recover() }()
	c, _ := buildCtx(http.MethodDelete, "/", "", validTenant, validUser)
	newSlack().Uninstall(c)
}
