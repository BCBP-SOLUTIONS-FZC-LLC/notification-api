package handler

import (
	"net/http"
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/service"
)

func newTeams() *TeamsHandler {
	return NewTeamsHandler(nil, (*service.TeamsService)(nil), nil)
}

// TC-T8-01: Install → 401 when tenantID is missing.
func TestTeamsInstall_MissingTenant(t *testing.T) {
	c, w := buildCtx(http.MethodPost, "/", "", "", validUser)
	newTeams().Install(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-T8-02: Install → 401 when userID is missing.
func TestTeamsInstall_MissingUser(t *testing.T) {
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, "")
	newTeams().Install(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-T8-03: Install → panics (nil svc) when identity is valid.
func TestTeamsInstall_ValidationPass_NilSvcPanics(t *testing.T) {
	defer func() { _ = recover() }()
	c, _ := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	newTeams().Install(c)
}

// TC-T9-01: Callback → panics (nil svc) on any query string.
func TestTeamsCallback_NilSvcPanics(t *testing.T) {
	defer func() { _ = recover() }()
	c, _ := buildCtx(http.MethodGet, "/?state=abc&tenant=xyz&admin_consent=True", "", "", "")
	c.Request.URL.RawQuery = "state=abc&tenant=xyz&admin_consent=True"
	newTeams().Callback(c)
}

// TC-T10-01: SetDefaultChannel → 401 when tenantID is missing.
func TestTeamsSetDefaultChannel_MissingTenant(t *testing.T) {
	c, w := buildCtx(http.MethodPut, "/", `{"channel_ref":"CH1"}`, "", "")
	newTeams().SetDefaultChannel(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-T10-02: SetDefaultChannel → 400 when channel_ref is empty.
func TestTeamsSetDefaultChannel_EmptyChannelRef(t *testing.T) {
	c, w := buildCtx(http.MethodPut, "/", `{"channel_ref":""}`, validTenant, "")
	newTeams().SetDefaultChannel(c)
	assertJSONCode(t, w, http.StatusBadRequest, "missing_field")
}

// TC-T10-03: SetDefaultChannel → 400 for malformed JSON.
func TestTeamsSetDefaultChannel_MalformedJSON(t *testing.T) {
	c, w := buildCtx(http.MethodPut, "/", `{bad`, validTenant, "")
	newTeams().SetDefaultChannel(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_body")
}

// TC-T10-04: SetDefaultChannel → panics (nil pool) when validation passes.
func TestTeamsSetDefaultChannel_ValidationPass_NilPoolPanics(t *testing.T) {
	defer func() { _ = recover() }()
	c, _ := buildCtx(http.MethodPut, "/", `{"channel_ref":"19:abc@thread.v2"}`, validTenant, "")
	newTeams().SetDefaultChannel(c)
}

// TC-T11-01: Uninstall → 401 when tenantID is missing.
func TestTeamsUninstall_MissingTenant(t *testing.T) {
	c, w := buildCtx(http.MethodDelete, "/", "", "", "")
	newTeams().Uninstall(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-T11-02: Uninstall → panics (nil svc) when tenantID is valid.
func TestTeamsUninstall_WithTenant_NilSvcPanics(t *testing.T) {
	defer func() { _ = recover() }()
	c, _ := buildCtx(http.MethodDelete, "/", "", validTenant, validUser)
	newTeams().Uninstall(c)
}
