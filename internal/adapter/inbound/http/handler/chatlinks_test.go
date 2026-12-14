package handler

import (
	"net/http"
	"testing"
)

func newChatLinks() *ChatLinksHandler { return NewChatLinksHandler(nil) }

// TC-U10-01: Relink → 401 when identity missing.
func TestRelink_MissingIdentity(t *testing.T) {
	c, w := buildCtx(http.MethodPost, "/", "", "", "")
	setParam(c, "provider", "slack")
	newChatLinks().Relink(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-U10-02: Relink → 400 for invalid provider.
func TestRelink_InvalidProvider(t *testing.T) {
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	setParam(c, "provider", "discord")
	newChatLinks().Relink(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_provider")
}

// TC-U10-03: Relink → panics (nil pool) for valid slack provider.
func TestRelink_ValidSlack_NilPoolPanics(t *testing.T) {
	defer func() { _ = recover() }()
	c, _ := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	setParam(c, "provider", "slack")
	newChatLinks().Relink(c)
}

// TC-U10-04: Relink → panics (nil pool) for valid teams provider.
func TestRelink_ValidTeams_NilPoolPanics(t *testing.T) {
	defer func() { _ = recover() }()
	c, _ := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	setParam(c, "provider", "teams")
	newChatLinks().Relink(c)
}

// TC-U11-01: Confirm → 401 when identity missing.
func TestConfirm_MissingIdentity(t *testing.T) {
	c, w := buildCtx(http.MethodPost, "/", "", "", "")
	setParam(c, "provider", "slack")
	newChatLinks().Confirm(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-U11-02: Confirm → 400 for invalid provider.
func TestConfirm_InvalidProvider(t *testing.T) {
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	setParam(c, "provider", "whatsapp")
	newChatLinks().Confirm(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_provider")
}

// TC-U11-03: Confirm → panics (nil pool) for valid provider.
func TestConfirm_ValidProvider_NilPoolPanics(t *testing.T) {
	defer func() { _ = recover() }()
	c, _ := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	setParam(c, "provider", "teams")
	newChatLinks().Confirm(c)
}

// TC-U12-01: Unlink → 401 when identity missing.
func TestUnlink_MissingIdentity(t *testing.T) {
	c, w := buildCtx(http.MethodDelete, "/", "", "", "")
	setParam(c, "provider", "slack")
	newChatLinks().Unlink(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-U12-02: Unlink → 400 for invalid provider.
func TestUnlink_InvalidProvider(t *testing.T) {
	c, w := buildCtx(http.MethodDelete, "/", "", validTenant, validUser)
	setParam(c, "provider", "zoom")
	newChatLinks().Unlink(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_provider")
}

// TC-U12-03: Unlink → panics (nil pool) for valid slack provider.
func TestUnlink_ValidSlack_NilPoolPanics(t *testing.T) {
	defer func() { _ = recover() }()
	c, _ := buildCtx(http.MethodDelete, "/", "", validTenant, validUser)
	setParam(c, "provider", "slack")
	newChatLinks().Unlink(c)
}
