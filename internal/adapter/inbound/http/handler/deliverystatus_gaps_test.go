package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/userprofile"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
)

// T-12-DEP-UNAVAIL-01: User Profile unavailable → 503 dependency_unavailable.
// This exercises the deliverystatus handler's upClient error path, which is
// reached AFTER the UUID validation but BEFORE any DB query.
//
// Test Case ID: T-12-DEP-UNAVAIL-01
func TestDeliveryStatus_UserProfileUnavailable_Returns503(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	tenantID := uuid.New().String()
	targetUserID := uuid.New().String()

	h := NewDeliveryStatusHandler(nil, NoopAddrHasher{}, userprofile.New(srv.URL))
	c, w := buildCtx(http.MethodGet, "/", "", tenantID, uuid.New().String())
	setParam(c, "id", targetUserID)
	h.Get(c)

	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
}
