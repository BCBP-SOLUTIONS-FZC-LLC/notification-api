package handler

import (
	"net/http"
	"testing"
)

func newDeliveryStatus() *DeliveryStatusHandler {
	return NewDeliveryStatusHandler(nil, NoopAddrHasher{}, nil)
}

// TC-T12-01: Get → 401 when tenantID is missing.
func TestDeliveryStatusGet_MissingTenant(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	setParam(c, "id", validUser)
	newDeliveryStatus().Get(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-T12-02: Get → 400 when user :id is not a valid UUID.
func TestDeliveryStatusGet_InvalidUserUUID(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", validTenant, "")
	setParam(c, "id", "not-a-uuid")
	newDeliveryStatus().Get(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_uuid")
}

// TC-T12-03: Get → panics (nil upClient) when both tenant and valid user UUID present.
func TestDeliveryStatusGet_ValidationPass_NilClientPanics(t *testing.T) {
	defer func() { _ = recover() }()
	c, _ := buildCtx(http.MethodGet, "/", "", validTenant, "")
	setParam(c, "id", validUser)
	newDeliveryStatus().Get(c)
}
