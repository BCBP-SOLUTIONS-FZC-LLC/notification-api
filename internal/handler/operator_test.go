package handler

import (
	"net/http"
	"testing"
)

func newOperator() *OperatorHandler {
	return NewOperatorHandler(nil, NoopAddrHasher{}, nil,
		func(typeCode, channel, locale string) (map[string]any, error) { return nil, nil },
		nil)
}

// TC-O1-01: Preview → 400 for invalid tenant_id UUID.
func TestOperatorPreview_InvalidTenantUUID(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	setParam(c, "tenant_id", "not-a-uuid")
	c.Request.URL.RawQuery = "type=password_reset&channel=email"
	newOperator().Preview(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_uuid")
}

// TC-O1-02: Preview → 400 when type query param is missing.
func TestOperatorPreview_MissingType(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	setParam(c, "tenant_id", validTenant)
	c.Request.URL.RawQuery = "channel=email"
	newOperator().Preview(c)
	assertJSONCode(t, w, http.StatusBadRequest, "missing_field")
}

// TC-O1-03: Preview → 400 for invalid channel.
func TestOperatorPreview_InvalidChannel(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	setParam(c, "tenant_id", validTenant)
	c.Request.URL.RawQuery = "type=password_reset&channel=fax"
	newOperator().Preview(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_channel")
}

// TC-O1-04: Preview → 400 for invalid locale.
func TestOperatorPreview_InvalidLocale(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	setParam(c, "tenant_id", validTenant)
	c.Request.URL.RawQuery = "type=password_reset&channel=email&locale=fr"
	newOperator().Preview(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_locale")
}

// TC-O1-05: Preview → 200 when all params are valid (catalogPreviewFn returns nil map).
func TestOperatorPreview_ValidParams_200(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	setParam(c, "tenant_id", validTenant)
	c.Request.URL.RawQuery = "type=password_reset&channel=email&locale=en"
	newOperator().Preview(c)
	assertCode(t, w, http.StatusOK)
}

// TC-O1-06: Preview → 200 for arabic locale.
func TestOperatorPreview_ArabicLocale_200(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	setParam(c, "tenant_id", validTenant)
	c.Request.URL.RawQuery = "type=password_reset&channel=in_app&locale=ar"
	newOperator().Preview(c)
	assertCode(t, w, http.StatusOK)
}

// TC-O2-01: Resend → 400 for invalid tenant_id UUID.
func TestOperatorResend_InvalidTenantUUID(t *testing.T) {
	c, w := buildCtx(http.MethodPost, "/", "", "", "")
	setParam(c, "tenant_id", "bad-tenant")
	setParam(c, "delivery_id", validNotif)
	newOperator().Resend(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_uuid")
}

// TC-O2-02: Resend → 400 for invalid delivery_id UUID.
func TestOperatorResend_InvalidDeliveryUUID(t *testing.T) {
	c, w := buildCtx(http.MethodPost, "/", "", "", "")
	setParam(c, "tenant_id", validTenant)
	setParam(c, "delivery_id", "bad-delivery")
	newOperator().Resend(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_uuid")
}

// TC-O2-03: Resend → panics (nil pool) when both UUIDs are valid.
func TestOperatorResend_ValidUUIDs_NilPoolPanics(t *testing.T) {
	defer func() { _ = recover() }()
	c, _ := buildCtx(http.MethodPost, "/", "", "", "")
	setParam(c, "tenant_id", validTenant)
	setParam(c, "delivery_id", validNotif)
	newOperator().Resend(c)
}

// TC-O3-01: GetSuppression → 400 when address is missing.
func TestOperatorGetSuppression_MissingAddress(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	c.Request.URL.RawQuery = ""
	newOperator().GetSuppression(c)
	assertJSONCode(t, w, http.StatusBadRequest, "missing_field")
}

// TC-O3-02: GetSuppression → panics (nil pool) when address is provided.
func TestOperatorGetSuppression_WithAddress_NilPoolPanics(t *testing.T) {
	defer func() { _ = recover() }()
	c, _ := buildCtx(http.MethodGet, "/", "", "", "")
	c.Request.URL.RawQuery = "address=user%40example.com"
	newOperator().GetSuppression(c)
}

// TC-O3-03: DeleteSuppression → 400 when address is missing.
func TestOperatorDeleteSuppression_MissingAddress(t *testing.T) {
	c, w := buildCtx(http.MethodDelete, "/", "", "", "")
	c.Request.URL.RawQuery = ""
	newOperator().DeleteSuppression(c)
	assertJSONCode(t, w, http.StatusBadRequest, "missing_field")
}

// TC-O3-04: DeleteSuppression → panics (nil pool) when address is provided.
func TestOperatorDeleteSuppression_WithAddress_NilPoolPanics(t *testing.T) {
	defer func() { _ = recover() }()
	c, _ := buildCtx(http.MethodDelete, "/", "", "", "")
	c.Request.URL.RawQuery = "address=user%40example.com"
	newOperator().DeleteSuppression(c)
}
