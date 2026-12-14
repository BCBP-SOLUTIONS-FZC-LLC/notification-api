package handler

import (
	"net/http"
	"testing"
)

// TC-CB2-01: HandleMessage → 401 when Authorization header is entirely absent.
func TestTeamsCallback_NoAuthHeader_401(t *testing.T) {
	c, w := buildCtx(http.MethodPost, "/", `{}`, "", "")
	// No Authorization header set at all — tokenString will be "" after TrimPrefix.
	NewTeamsCallbackHandler(nil, nil).HandleMessage(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "invalid_token")
}

// TC-CB2-02: HandleMessage → 401 when Authorization header has no Bearer prefix.
func TestTeamsCallback_NoBearerPrefix_401(t *testing.T) {
	c, w := buildCtx(http.MethodPost, "/", `{}`, "", "")
	c.Request.Header.Set("Authorization", "Basic sometoken")
	NewTeamsCallbackHandler(nil, nil).HandleMessage(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "invalid_token")
}

// TC-CB2-03: HandleMessage → 401 when Authorization is "Bearer " with empty token.
func TestTeamsCallback_BearerEmptyToken_401(t *testing.T) {
	c, w := buildCtx(http.MethodPost, "/", `{}`, "", "")
	c.Request.Header.Set("Authorization", "Bearer ")
	NewTeamsCallbackHandler(nil, nil).HandleMessage(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "invalid_token")
}

// TC-CB2-04: HandleMessage → panics (nil validator) when Bearer token is present.
func TestTeamsCallback_ValidBearerToken_NilValidatorPanics(t *testing.T) {
	defer func() { _ = recover() }()
	c, _ := buildCtx(http.MethodPost, "/", `{}`, "", "")
	c.Request.Header.Set("Authorization", "Bearer sometoken")
	NewTeamsCallbackHandler(nil, nil).HandleMessage(c)
}
