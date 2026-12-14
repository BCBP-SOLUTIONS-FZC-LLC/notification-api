package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/inbound/http/middleware"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/userprofile"
	"github.com/google/uuid"
)

// U-9-DEP-UNAVAIL: User Profile returns non-200 → 503 dependency_unavailable.
// This exercises the channels handler's upClient error path without a real DB
// or pool — the handler returns before reaching any DB query.
//
// Test Case ID: U-9-DEP-UNAVAIL-01
func TestChannels_UserProfileUnavailable_Returns503(t *testing.T) {
	// Mock User Profile server that returns 503
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	tenantID := uuid.New().String()
	userID := uuid.New().String()

	h := NewChannelsHandler(nil, userprofile.New(srv.URL), NoopAddrHasher{})
	c, w := buildCtx(http.MethodGet, "/", "", tenantID, userID)
	c.Set(middleware.CtxTenantRoles, []string{})
	h.Channels(c)

	assertJSONCode(t, w, http.StatusServiceUnavailable, "dependency_unavailable")
}

// U-9-DEP-UNAVAIL-02: User Profile network error → 503
func TestChannels_UserProfileNetworkError_Returns503(t *testing.T) {
	tenantID := uuid.New().String()
	userID := uuid.New().String()

	// Point to a port with nothing listening
	h := NewChannelsHandler(nil, userprofile.New("http://127.0.0.1:1"), NoopAddrHasher{})
	c, w := buildCtx(http.MethodGet, "/", "", tenantID, userID)
	h.Channels(c)

	assertJSONCode(t, w, http.StatusServiceUnavailable, "dependency_unavailable")
}
