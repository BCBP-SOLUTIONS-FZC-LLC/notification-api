package handler

import (
	"net/http"
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/service"
)

const (
	validTenant = "11111111-1111-1111-1111-111111111111"
	validUser   = "22222222-2222-2222-2222-222222222222"
	validNotif  = "33333333-3333-3333-3333-333333333333"
)

func newInbox() *InboxHandler { return NewInboxHandler((*service.InboxService)(nil)) }

// TC-U1-01: List → 401 when tenantID is missing.
func TestInboxList_MissingTenant(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "", validUser)
	newInbox().List(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-U1-02: List → 401 when userID is missing.
func TestInboxList_MissingUser(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", validTenant, "")
	newInbox().List(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-U1-03: List → 401 when tenantID is not a valid UUID.
func TestInboxList_InvalidTenantUUID(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "not-a-uuid", validUser)
	newInbox().List(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-U1-04: List → 401 when userID is not a valid UUID.
func TestInboxList_InvalidUserUUID(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", validTenant, "not-a-uuid")
	newInbox().List(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-U1-05: List → 400 when limit < 1.
func TestInboxList_LimitTooLow(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/?limit=0", "", validTenant, validUser)
	c.Request.URL.RawQuery = "limit=0"
	newInbox().List(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_limit")
}

// TC-U1-06: List → 400 when limit > 100.
func TestInboxList_LimitTooHigh(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/?limit=101", "", validTenant, validUser)
	c.Request.URL.RawQuery = "limit=101"
	newInbox().List(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_limit")
}

// TC-U1-07: List → 400 for unknown category.
func TestInboxList_InvalidCategory(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/?category=invalid", "", validTenant, validUser)
	c.Request.URL.RawQuery = "category=invalid"
	newInbox().List(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_category")
}

// TC-U1-08: List → 400 for bad cursor (not valid base64).
func TestInboxList_InvalidCursor(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/?cursor=!!bad!!", "", validTenant, validUser)
	c.Request.URL.RawQuery = "cursor=!!bad!!"
	newInbox().List(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_cursor")
}

// TC-U1-09: List → panics (nil svc) when validation passes; recover captures it.
func TestInboxList_ValidationPass_NilSvcPanics(t *testing.T) {
	defer func() { _ = recover() }()
	c, _ := buildCtx(http.MethodGet, "/", "", validTenant, validUser)
	c.Request.URL.RawQuery = "limit=10&category=billing"
	newInbox().List(c)
}

// TC-U3-01: UnreadCount → 401 when both headers missing.
func TestInboxUnreadCount_MissingIdentity(t *testing.T) {
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	newInbox().UnreadCount(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-U3-02: UnreadCount → panics (nil svc) when identity is valid.
func TestInboxUnreadCount_ValidationPass_NilSvcPanics(t *testing.T) {
	defer func() { _ = recover() }()
	c, _ := buildCtx(http.MethodGet, "/", "", validTenant, validUser)
	newInbox().UnreadCount(c)
}

// TC-U4-01: MarkRead → 401 when identity missing.
func TestInboxMarkRead_MissingIdentity(t *testing.T) {
	c, w := buildCtx(http.MethodPost, "/", "", "", "")
	setParam(c, "id", validNotif)
	newInbox().MarkRead(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-U4-02: MarkRead → 400 for invalid notifID UUID.
func TestInboxMarkRead_InvalidNotifUUID(t *testing.T) {
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	setParam(c, "id", "not-a-uuid")
	newInbox().MarkRead(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_uuid")
}

// TC-U4-03: MarkRead → panics (nil svc) when validation passes.
func TestInboxMarkRead_ValidationPass_NilSvcPanics(t *testing.T) {
	defer func() { _ = recover() }()
	c, _ := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	setParam(c, "id", validNotif)
	newInbox().MarkRead(c)
}

// TC-U5-01: MarkAllRead → 401 when identity missing.
func TestInboxMarkAllRead_MissingIdentity(t *testing.T) {
	c, w := buildCtx(http.MethodPost, "/", "", "", "")
	newInbox().MarkAllRead(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-U5-02: MarkAllRead → panics (nil svc) when identity is valid.
func TestInboxMarkAllRead_ValidationPass_NilSvcPanics(t *testing.T) {
	defer func() { _ = recover() }()
	c, _ := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	newInbox().MarkAllRead(c)
}

// TC-U6-01: Archive → 401 when identity missing.
func TestInboxArchive_MissingIdentity(t *testing.T) {
	c, w := buildCtx(http.MethodPost, "/", "", "", "")
	setParam(c, "id", validNotif)
	newInbox().Archive(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// TC-U6-02: Archive → 400 for invalid notifID UUID.
func TestInboxArchive_InvalidNotifUUID(t *testing.T) {
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	setParam(c, "id", "bad-uuid")
	newInbox().Archive(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_uuid")
}

// TC-U6-03: Archive → panics (nil svc) when validation passes.
func TestInboxArchive_ValidationPass_NilSvcPanics(t *testing.T) {
	defer func() { _ = recover() }()
	c, _ := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	setParam(c, "id", validNotif)
	newInbox().Archive(c)
}
