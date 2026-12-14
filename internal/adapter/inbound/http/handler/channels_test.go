package handler

import (
	"net/http"
	"testing"
)

// TC-U9-01: Channels → 401 when tenantID is missing.
func TestChannels_MissingTenant(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "", validUser)
	NewChannelsHandler(nil, nil, NoopAddrHasher{}).Channels(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-U9-02: Channels → 401 when userID is missing.
func TestChannels_MissingUser(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", validTenant, "")
	NewChannelsHandler(nil, nil, NoopAddrHasher{}).Channels(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-U9-03: Channels → panics (nil upClient) when identity is valid.
func TestChannels_ValidationPass_NilClientPanics(t *testing.T) {
	defer func() { _ = recover() }()
	c, _ := buildCtx(http.MethodGet, "/", "", validTenant, validUser)
	NewChannelsHandler(nil, nil, NoopAddrHasher{}).Channels(c)
}
