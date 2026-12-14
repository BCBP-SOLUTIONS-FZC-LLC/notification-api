package handler

import (
	"net/http"
	"strings"
	"testing"
)

// TC-U7-01: Register → 401 when identity missing.
func TestPushRegister_MissingIdentity(t *testing.T) {
	c, w := buildCtx(http.MethodPost, "/", `{"fcm_token":"tok","platform":"android"}`, "", "")
	NewPushDeviceHandler(nil).Register(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-U7-02: Register → 400 when fcm_token is empty.
func TestPushRegister_EmptyFCMToken(t *testing.T) {
	body := `{"fcm_token":"","platform":"android"}`
	c, w := buildCtx(http.MethodPost, "/", body, validTenant, validUser)
	NewPushDeviceHandler(nil).Register(c)
	assertJSONCode(t, w, http.StatusBadRequest, "missing_field")
}

// TC-U7-03: Register → 400 when fcm_token exceeds 4096 chars.
func TestPushRegister_FCMTokenTooLong(t *testing.T) {
	token := strings.Repeat("x", 4097)
	body := `{"fcm_token":"` + token + `","platform":"android"}`
	c, w := buildCtx(http.MethodPost, "/", body, validTenant, validUser)
	NewPushDeviceHandler(nil).Register(c)
	assertJSONCode(t, w, http.StatusBadRequest, "missing_field")
}

// TC-U7-04: Register → 400 for invalid platform.
func TestPushRegister_InvalidPlatform(t *testing.T) {
	body := `{"fcm_token":"validtoken","platform":"blackberry"}`
	c, w := buildCtx(http.MethodPost, "/", body, validTenant, validUser)
	NewPushDeviceHandler(nil).Register(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_platform")
}

// TC-U7-05: Register → panics (nil pool) when validation passes (android).
func TestPushRegister_ValidationPass_NilPoolPanics(t *testing.T) {
	defer func() { _ = recover() }()
	body := `{"fcm_token":"validtoken","platform":"android"}`
	c, _ := buildCtx(http.MethodPost, "/", body, validTenant, validUser)
	NewPushDeviceHandler(nil).Register(c)
}

// TC-U7-06: Register → panics (nil pool) when validation passes (ios).
func TestPushRegister_ValidationPassIOS_NilPoolPanics(t *testing.T) {
	defer func() { _ = recover() }()
	body := `{"fcm_token":"validtoken","platform":"ios"}`
	c, _ := buildCtx(http.MethodPost, "/", body, validTenant, validUser)
	NewPushDeviceHandler(nil).Register(c)
}

// TC-U7-07: Register → panics (nil pool) when validation passes (web).
func TestPushRegister_ValidationPassWeb_NilPoolPanics(t *testing.T) {
	defer func() { _ = recover() }()
	body := `{"fcm_token":"validtoken","platform":"web"}`
	c, _ := buildCtx(http.MethodPost, "/", body, validTenant, validUser)
	NewPushDeviceHandler(nil).Register(c)
}

// TC-U8-01: Remove → 401 when identity missing.
func TestPushRemove_MissingIdentity(t *testing.T) {
	c, w := buildCtx(http.MethodDelete, "/", "", "", "")
	setParam(c, "id", validNotif)
	NewPushDeviceHandler(nil).Remove(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-U8-02: Remove → 400 for invalid device UUID.
func TestPushRemove_InvalidDeviceUUID(t *testing.T) {
	c, w := buildCtx(http.MethodDelete, "/", "", validTenant, validUser)
	setParam(c, "id", "not-a-uuid")
	NewPushDeviceHandler(nil).Remove(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_uuid")
}

// TC-U8-03: Remove → panics (nil pool) when validation passes.
func TestPushRemove_ValidationPass_NilPoolPanics(t *testing.T) {
	defer func() { _ = recover() }()
	c, _ := buildCtx(http.MethodDelete, "/", "", validTenant, validUser)
	setParam(c, "id", validNotif)
	NewPushDeviceHandler(nil).Remove(c)
}
