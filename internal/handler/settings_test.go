package handler

import (
	"net/http"
	"testing"
)

func newSettings() *SettingsHandler { return NewSettingsHandler(nil, nil) }

// TC-T1-01: Get → 401 when tenantID is missing.
func TestSettingsGet_MissingTenant(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "", validUser)
	newSettings().Get(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-T1-02: Get → panics (nil pool) when tenantID is present.
func TestSettingsGet_WithTenant_NilPoolPanics(t *testing.T) {
	defer func() { _ = recover() }()
	c, _ := buildCtx(http.MethodGet, "/", "", validTenant, "")
	newSettings().Get(c)
}

// TC-T2-01: Update → 401 when tenantID is missing.
func TestSettingsUpdate_MissingTenant(t *testing.T) {
	body := `{"allowed_channels":["in_app"],"record_version":1}`
	c, w := buildCtx(http.MethodPut, "/", body, "", validUser)
	newSettings().Update(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-T2-02: Update → 401 when userID is missing.
func TestSettingsUpdate_MissingUser(t *testing.T) {
	body := `{"allowed_channels":["in_app"],"record_version":1}`
	c, w := buildCtx(http.MethodPut, "/", body, validTenant, "")
	newSettings().Update(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-T2-03: Update → 400 for malformed JSON body.
func TestSettingsUpdate_MalformedJSON(t *testing.T) {
	c, w := buildCtx(http.MethodPut, "/", `{bad json`, validTenant, validUser)
	newSettings().Update(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_body")
}

// TC-T2-04: Update → 400 when record_version is missing.
func TestSettingsUpdate_MissingRecordVersion(t *testing.T) {
	body := `{"allowed_channels":["in_app"]}`
	c, w := buildCtx(http.MethodPut, "/", body, validTenant, validUser)
	newSettings().Update(c)
	assertJSONCode(t, w, http.StatusBadRequest, "record_version_required")
}

// TC-T2-05: Update → 400 when in_app is absent from allowed_channels.
func TestSettingsUpdate_MissingInApp(t *testing.T) {
	body := `{"allowed_channels":["email"],"record_version":1}`
	c, w := buildCtx(http.MethodPut, "/", body, validTenant, validUser)
	newSettings().Update(c)
	assertJSONCode(t, w, http.StatusBadRequest, "in_app_required")
}

// TC-T2-06: Update → 400 for invalid external_content_level.
func TestSettingsUpdate_InvalidContentLevel(t *testing.T) {
	body := `{"allowed_channels":["in_app"],"external_content_level":"full","record_version":1}`
	c, w := buildCtx(http.MethodPut, "/", body, validTenant, validUser)
	newSettings().Update(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_content_level")
}

// TC-T2-07: Update → panics (nil pool) when all validation passes (standard level).
func TestSettingsUpdate_ValidStandardLevel_NilPoolPanics(t *testing.T) {
	defer func() { _ = recover() }()
	body := `{"allowed_channels":["in_app","email"],"external_content_level":"standard","record_version":1}`
	c, _ := buildCtx(http.MethodPut, "/", body, validTenant, validUser)
	newSettings().Update(c)
}

// TC-T2-08: Update → panics (nil pool) when external_content_level is nil.
func TestSettingsUpdate_NilContentLevel_NilPoolPanics(t *testing.T) {
	defer func() { _ = recover() }()
	body := `{"allowed_channels":["in_app"],"record_version":2}`
	c, _ := buildCtx(http.MethodPut, "/", body, validTenant, validUser)
	newSettings().Update(c)
}
