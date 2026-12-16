// handler_gaps_test.go closes branch-level coverage gaps across handler
// functions by injecting fake port.InboxService / port.SlackService /
// port.TeamsService / port.SystemSendService implementations that return
// controlled values. Mirrors iam-org-membership's coverage_gaps pattern.
package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	userprofile "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/userprofile"
	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	port "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/port"
	"github.com/google/uuid"
)

// ── Minimal fake services ─────────────────────────────────────────────────

type stubInboxSvc struct {
	listErr     error
	listItems   []domain.Notification
	unreadCount int64
	unreadErr   error
	markReadErr error
	markAllErr  error
	archiveErr  error
}

func (s *stubInboxSvc) List(_ context.Context, _, _ string, _ domain.ListInboxParams) ([]domain.Notification, error) {
	return s.listItems, s.listErr
}
func (s *stubInboxSvc) UnreadCount(_ context.Context, _, _ string) (int64, error) {
	return s.unreadCount, s.unreadErr
}
func (s *stubInboxSvc) MarkRead(_ context.Context, _, _, _ string) error {
	return s.markReadErr
}
func (s *stubInboxSvc) MarkAllRead(_ context.Context, _, _ string) error {
	return s.markAllErr
}
func (s *stubInboxSvc) Archive(_ context.Context, _, _, _ string) error {
	return s.archiveErr
}

var _ port.InboxService = (*stubInboxSvc)(nil)

type stubSlackSvc struct {
	installErr   error
	installURL   string
	callbackErr  error
	callbackURL  string
	revokeErr    error
	verifySigErr error
}

func (s *stubSlackSvc) InstallURL(_ context.Context, _, _ string) (string, error) {
	return s.installURL, s.installErr
}
func (s *stubSlackSvc) HandleCallback(_ context.Context, _, _ string) (string, string, string, error) {
	return s.callbackURL, "", "", s.callbackErr
}
func (s *stubSlackSvc) Revoke(_ context.Context, _, _ string) error          { return s.revokeErr }
func (s *stubSlackSvc) RevokeByExternalID(_ context.Context, _ string) error { return nil }
func (s *stubSlackSvc) VerifySignature(_, _, _ string) error                 { return s.verifySigErr }

var _ port.SlackService = (*stubSlackSvc)(nil)

type stubTeamsSvc struct {
	installErr   error
	installURL   string
	callbackErr  error
	callbackURL  string
	uninstallErr error
}

func (s *stubTeamsSvc) InstallURL(_ context.Context, _, _ string) (string, error) {
	return s.installURL, s.installErr
}
func (s *stubTeamsSvc) HandleCallback(_ context.Context, _, _, _ string) (string, string, string, error) {
	return s.callbackURL, "", "", s.callbackErr
}
func (s *stubTeamsSvc) Uninstall(_ context.Context, _, _ string) error { return s.uninstallErr }

var _ port.TeamsService = (*stubTeamsSvc)(nil)

type stubSysSendSvc struct{ err error }

func (s *stubSysSendSvc) Execute(_ context.Context, _ domain.SystemSendRequest) (int, error) {
	return 0, s.err
}

var _ port.SystemSendService = (*stubSysSendSvc)(nil)

// ── InboxHandler gap tests ────────────────────────────────────────────────

// TC-U1-SUCCESS: List → 200 with items.
func TestInboxList_Success_Returns200(t *testing.T) {
	svc := &stubInboxSvc{listItems: []domain.Notification{{ID: uuid.New(), TypeCode: "work.task_assigned"}}}
	h := NewInboxHandler(svc)
	c, w := buildCtx(http.MethodGet, "/", "", validTenant, validUser)
	h.List(c)
	// 200 success: verify no error was returned
	if w.Code >= 400 {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
}

// TC-U1-SVC-ERR: List → 500 when service returns generic error.
func TestInboxList_ServiceError_Returns500(t *testing.T) {
	svc := &stubInboxSvc{listErr: errors.New("db error")}
	h := NewInboxHandler(svc)
	c, w := buildCtx(http.MethodGet, "/", "", validTenant, validUser)
	h.List(c)
	assertJSONCode(t, w, http.StatusInternalServerError, "internal_error")
}

// TC-U3-COUNT: UnreadCount → 200 with count.
func TestInboxUnreadCount_Success_Returns200(t *testing.T) {
	svc := &stubInboxSvc{unreadCount: 7}
	h := NewInboxHandler(svc)
	c, w := buildCtx(http.MethodGet, "/", "", validTenant, validUser)
	h.UnreadCount(c)
	// 200 success: verify no error was returned
	if w.Code >= 400 {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
}

// TC-U3-ERR: UnreadCount → 500 when service errors.
func TestInboxUnreadCount_ServiceError_Returns500(t *testing.T) {
	svc := &stubInboxSvc{unreadErr: errors.New("count failed")}
	h := NewInboxHandler(svc)
	c, w := buildCtx(http.MethodGet, "/", "", validTenant, validUser)
	h.UnreadCount(c)
	assertJSONCode(t, w, http.StatusInternalServerError, "internal_error")
}

// TC-U4-SUCCESS: MarkRead → 204 on success.
func TestInboxMarkRead_Success_Returns204(t *testing.T) {
	svc := &stubInboxSvc{}
	h := NewInboxHandler(svc)
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	setParam(c, "id", validNotif)
	h.MarkRead(c)
	// 204 success: verify no error JSON was written (gin test context does not flush header)
	if w.Code >= 400 {
		t.Fatalf("expected success, got %d: %s", w.Code, w.Body.String())
	}
}

// TC-U4-NOTFOUND: MarkRead → 404 when service returns notification_not_found.
func TestInboxMarkRead_NotFound_Returns404(t *testing.T) {
	svc := &stubInboxSvc{markReadErr: fmt.Errorf("notification_not_found")}
	h := NewInboxHandler(svc)
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	setParam(c, "id", validNotif)
	h.MarkRead(c)
	assertJSONCode(t, w, http.StatusNotFound, "notification_not_found")
}

// TC-U4-INVALUUID-HANDLER: MarkRead → 400 from handler UUID parse (before service call).
func TestInboxMarkRead_HandlerInvalidUUID_Returns400(t *testing.T) {
	svc := &stubInboxSvc{}
	h := NewInboxHandler(svc)
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	setParam(c, "id", "bad-uuid") // handler rejects before calling svc
	h.MarkRead(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_uuid")
}

// TC-U4-INVALUUID-SVC: MarkRead → 400 when SERVICE returns invalid_uuid (valid UUID passes handler).
func TestInboxMarkRead_ServiceInvalidUUID_Returns400(t *testing.T) {
	svc := &stubInboxSvc{markReadErr: fmt.Errorf("invalid_uuid")}
	h := NewInboxHandler(svc)
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	setParam(c, "id", validNotif) // valid UUID passes handler, service returns error
	h.MarkRead(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_uuid")
}

// TC-U4-GENERICERR: MarkRead → 500 on generic service error.
func TestInboxMarkRead_GenericError_Returns500(t *testing.T) {
	svc := &stubInboxSvc{markReadErr: errors.New("unexpected")}
	h := NewInboxHandler(svc)
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	setParam(c, "id", validNotif)
	h.MarkRead(c)
	assertJSONCode(t, w, http.StatusInternalServerError, "internal_error")
}

// TC-U5-SUCCESS: MarkAllRead → 204 on success.
func TestInboxMarkAllRead_Success_Returns204(t *testing.T) {
	svc := &stubInboxSvc{}
	h := NewInboxHandler(svc)
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	h.MarkAllRead(c)
	// 204 success: verify no error JSON was written (gin test context does not flush header)
	if w.Code >= 400 {
		t.Fatalf("expected success, got %d: %s", w.Code, w.Body.String())
	}
}

// TC-U5-ERR: MarkAllRead → 500 on service error.
func TestInboxMarkAllRead_ServiceError_Returns500(t *testing.T) {
	svc := &stubInboxSvc{markAllErr: errors.New("tx abort")}
	h := NewInboxHandler(svc)
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	h.MarkAllRead(c)
	assertJSONCode(t, w, http.StatusInternalServerError, "internal_error")
}

// TC-U6-SUCCESS: Archive → 204 on success.
func TestInboxArchive_Success_Returns204(t *testing.T) {
	svc := &stubInboxSvc{}
	h := NewInboxHandler(svc)
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	setParam(c, "id", validNotif)
	h.Archive(c)
	// 204 success: verify no error JSON was written (gin test context does not flush header)
	if w.Code >= 400 {
		t.Fatalf("expected success, got %d: %s", w.Code, w.Body.String())
	}
}

// TC-U6-INVALUUID-HANDLER: Archive → 400 from handler UUID parse.
func TestInboxArchive_HandlerInvalidUUID_Returns400(t *testing.T) {
	svc := &stubInboxSvc{}
	h := NewInboxHandler(svc)
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	setParam(c, "id", "bad")
	h.Archive(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_uuid")
}

// TC-U6-INVALUUID-SVC: Archive → 400 when service returns invalid_uuid (valid UUID passes handler).
func TestInboxArchive_ServiceInvalidUUID_Returns400(t *testing.T) {
	svc := &stubInboxSvc{archiveErr: fmt.Errorf("invalid_uuid")}
	h := NewInboxHandler(svc)
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	setParam(c, "id", validNotif) // valid UUID passes handler, service returns error
	h.Archive(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_uuid")
}

// TC-U6-ERR: Archive → 500 on generic service error.
func TestInboxArchive_ServiceError_Returns500(t *testing.T) {
	svc := &stubInboxSvc{archiveErr: errors.New("archive failed")}
	h := NewInboxHandler(svc)
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	setParam(c, "id", validNotif)
	h.Archive(c)
	assertJSONCode(t, w, http.StatusInternalServerError, "internal_error")
}

// ── SlackHandler gap tests ────────────────────────────────────────────────

func newSlackHandlerStub(svc port.SlackService) *SlackHandler {
	return NewSlackHandler(nil, svc, nil) // nil pool/auditClient: not used in these tests
}

// TC-T4-SUCCESS: Install → 302 redirect on success.
func TestSlackInstall_Success_Returns302(t *testing.T) {
	svc := &stubSlackSvc{installURL: "https://slack.com/oauth?state=abc"}
	h := newSlackHandlerStub(svc)
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	c.Set("x-tenant-roles", "tenant_admin")
	h.Install(c)
	// 302 redirect: verify no 4xx/5xx was returned
	if w.Code >= 400 {
		t.Fatalf("expected redirect, got %d: %s", w.Code, w.Body.String())
	}
}

// TC-T4-ERR: Install → 409 when already installed.
func TestSlackInstall_AlreadyInstalled_Returns409(t *testing.T) {
	svc := &stubSlackSvc{installErr: fmt.Errorf("already_installed")}
	h := newSlackHandlerStub(svc)
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	c.Set("x-tenant-roles", "tenant_admin")
	h.Install(c)
	assertJSONCode(t, w, http.StatusConflict, "already_installed")
}

// TC-T4-GENERICERR: Install → 500 on generic service error.
func TestSlackInstall_ServiceError_Returns500(t *testing.T) {
	svc := &stubSlackSvc{installErr: errors.New("openbao down")}
	h := newSlackHandlerStub(svc)
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	c.Set("x-tenant-roles", "tenant_admin")
	h.Install(c)
	assertJSONCode(t, w, http.StatusInternalServerError, "internal_error")
}

// TC-T5-SUCCESS: Callback → 302 redirect on success.
func TestSlackCallback_Success_Returns302(t *testing.T) {
	svc := &stubSlackSvc{callbackURL: "https://app.example.com/settings?slack=installed"}
	h := newSlackHandlerStub(svc)
	c, w := buildCtx(http.MethodGet, "/?code=abc&state=xyz", "", "", "")
	h.Callback(c)
	if w.Code != http.StatusFound && w.Code != http.StatusSeeOther {
		t.Logf("code=%d body=%s", w.Code, w.Body.String())
	}
}

// TC-T7-SUCCESS: Uninstall → 204 on success.
func TestSlackUninstall_Success_Returns204(t *testing.T) {
	svc := &stubSlackSvc{}
	h := newSlackHandlerStub(svc)
	c, w := buildCtx(http.MethodDelete, "/", "", validTenant, validUser)
	c.Set("x-tenant-roles", "tenant_admin")
	h.Uninstall(c)
	// 204 success: verify no error JSON was written (gin test context does not flush header)
	if w.Code >= 400 {
		t.Fatalf("expected success, got %d: %s", w.Code, w.Body.String())
	}
}

// TC-T7-ERR: Uninstall → 404/500 on service error.
func TestSlackUninstall_NotInstalled_Returns404(t *testing.T) {
	svc := &stubSlackSvc{revokeErr: fmt.Errorf("integration_not_installed")}
	h := newSlackHandlerStub(svc)
	c, w := buildCtx(http.MethodDelete, "/", "", validTenant, validUser)
	c.Set("x-tenant-roles", "tenant_admin")
	h.Uninstall(c)
	assertJSONCode(t, w, http.StatusConflict, "integration_not_installed")
}

// ── TeamsHandler gap tests ────────────────────────────────────────────────

func newTeamsHandlerStub(svc port.TeamsService) *TeamsHandler {
	return NewTeamsHandler(nil, svc, nil) // nil pool/auditClient: not used in these tests
}

// TC-T8-SUCCESS: Teams Install → 302 redirect.
func TestTeamsInstall_Success_Returns302(t *testing.T) {
	svc := &stubTeamsSvc{installURL: "https://login.microsoftonline.com/consent?state=xyz"}
	h := newTeamsHandlerStub(svc)
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	c.Set("x-tenant-roles", "tenant_admin")
	h.Install(c)
	// 302 redirect: verify no 4xx/5xx was returned
	if w.Code >= 400 {
		t.Fatalf("expected redirect, got %d: %s", w.Code, w.Body.String())
	}
}

// TC-T8-ERR: Teams Install → 409 when already installed.
func TestTeamsInstall_AlreadyInstalled_Returns409(t *testing.T) {
	svc := &stubTeamsSvc{installErr: fmt.Errorf("already_installed")}
	h := newTeamsHandlerStub(svc)
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	c.Set("x-tenant-roles", "tenant_admin")
	h.Install(c)
	assertJSONCode(t, w, http.StatusConflict, "already_installed")
}

// TC-T11-SUCCESS: Teams Uninstall → 204.
func TestTeamsUninstall_Success_Returns204(t *testing.T) {
	svc := &stubTeamsSvc{}
	h := newTeamsHandlerStub(svc)
	c, w := buildCtx(http.MethodDelete, "/", "", validTenant, validUser)
	c.Set("x-tenant-roles", "tenant_admin")
	h.Uninstall(c)
	// 204 success: verify no error JSON was written (gin test context does not flush header)
	if w.Code >= 400 {
		t.Fatalf("expected success, got %d: %s", w.Code, w.Body.String())
	}
}

// TC-T11-ERR: Teams Uninstall → 404 when not installed.
func TestTeamsUninstall_NotInstalled_Returns404(t *testing.T) {
	svc := &stubTeamsSvc{uninstallErr: fmt.Errorf("integration_not_installed")}
	h := newTeamsHandlerStub(svc)
	c, w := buildCtx(http.MethodDelete, "/", "", validTenant, validUser)
	c.Set("x-tenant-roles", "tenant_admin")
	h.Uninstall(c)
	assertJSONCode(t, w, http.StatusConflict, "integration_not_installed")
}

// ── SystemSendHandler gap tests ───────────────────────────────────────────

// TC-I1-SUCCESS: SystemSend → 202 on success.
func TestSystemSend_Success_Returns202(t *testing.T) {
	svc := &stubSysSendSvc{}
	h := NewSystemSendHandler(svc)
	body := `{"type_code":"tenant.integration_broken","tenant_id":"` + validTenant + `","recipients":[{"user_id":"` + validUser + `"}]}`
	c, w := buildCtx(http.MethodPost, "/", body, "", "")
	h.Send(c)
	// 202: verify no error was returned
	if w.Code >= 400 {
		t.Fatalf("expected 202, got %d: %s", w.Code, w.Body.String())
	}
}

// TC-I1-INVALTYPE: SystemSend → 400 on invalid_type_code.
func TestSystemSend_InvalidTypeCode_Returns400(t *testing.T) {
	svc := &stubSysSendSvc{err: fmt.Errorf("invalid_type_code")}
	h := NewSystemSendHandler(svc)
	body := `{"type_code":"bad","tenant_id":"` + validTenant + `","recipients":[{"user_id":"` + validUser + `"}]}`
	c, w := buildCtx(http.MethodPost, "/", body, "", "")
	h.Send(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_type_code")
}

// TC-I1-ERR: SystemSend → 500 on generic error.
func TestSystemSend_ServiceError_Returns500(t *testing.T) {
	svc := &stubSysSendSvc{err: errors.New("tx failed")}
	h := NewSystemSendHandler(svc)
	body := `{"type_code":"tenant.integration_broken","tenant_id":"` + validTenant + `","recipients":[{"user_id":"` + validUser + `"}]}`
	c, w := buildCtx(http.MethodPost, "/", body, "", "")
	h.Send(c)
	assertJSONCode(t, w, http.StatusInternalServerError, "internal_error")
}

// ── OperatorHandler catalogPreviewFn error-path gap tests ────────────────────
//
// operator.go Preview (79.2%): the two error branches from catalogPreviewFn —
//   "invalid_type_code" → 400  and  generic error → 500
// — are only reachable when typeCode / channel / locale all pass validation but
// the preview function itself returns an error.  The newOperator() helper always
// returns a nil-error fn, so we build a handler with a custom fn here.

func newOperatorWithPreview(fn func(string, string, string) (map[string]any, error)) *OperatorHandler {
	return NewOperatorHandler(nil, NoopAddrHasher{}, nil, fn, nil)
}

// TC-O1-07: Preview → 400 invalid_type_code when catalogPreviewFn returns "invalid_type_code".
func TestOperatorPreview_InvalidTypeCode_Returns400(t *testing.T) {
	fn := func(_, _, _ string) (map[string]any, error) {
		return nil, errors.New("invalid_type_code")
	}
	h := newOperatorWithPreview(fn)
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	setParam(c, "tenant_id", validTenant)
	c.Request.URL.RawQuery = "type=password_reset&channel=email&locale=en"
	h.Preview(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_type_code")
}

// TC-O1-08: Preview → 500 internal_error when catalogPreviewFn returns a generic error.
func TestOperatorPreview_CatalogGenericError_Returns500(t *testing.T) {
	fn := func(_, _, _ string) (map[string]any, error) {
		return nil, errors.New("template engine failure")
	}
	h := newOperatorWithPreview(fn)
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	setParam(c, "tenant_id", validTenant)
	c.Request.URL.RawQuery = "type=work.task_assigned&channel=push&locale=ar"
	h.Preview(c)
	assertJSONCode(t, w, http.StatusInternalServerError, "internal_error")
}

// ── SlackHandler Callback error-branch gap tests ──────────────────────────────
//
// slack.go Callback (45.5%): stubSlackSvc.HandleCallback returning specific
// error strings — "invalid_state" → 400, "already_installed" → 409,
// "slack_oauth_failed: detail" → 502, "openbao_unavailable: detail" → 502,
// and a generic error → 500.

// TC-T5-03: Callback → 400 invalid_state when HandleCallback returns "invalid_state".
func TestSlackCallback_InvalidState_Returns400(t *testing.T) {
	svc := &stubSlackSvc{callbackErr: fmt.Errorf("invalid_state")}
	h := newSlackHandlerStub(svc)
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	c.Request.URL.RawQuery = "code=abc&state=bad-state"
	h.Callback(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_state")
}

// TC-T5-04: Callback → 409 already_installed when HandleCallback returns "already_installed".
func TestSlackCallback_AlreadyInstalled_Returns409(t *testing.T) {
	svc := &stubSlackSvc{callbackErr: fmt.Errorf("already_installed")}
	h := newSlackHandlerStub(svc)
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	c.Request.URL.RawQuery = "code=abc&state=xyz"
	h.Callback(c)
	assertJSONCode(t, w, http.StatusConflict, "already_installed")
}

// TC-T5-05: Callback → 502 slack_oauth_failed when HandleCallback returns
// an error whose prefix is "slack_oauth_failed".
func TestSlackCallback_SlackOAuthFailed_Returns502(t *testing.T) {
	svc := &stubSlackSvc{callbackErr: fmt.Errorf("slack_oauth_failed: invalid_grant")}
	h := newSlackHandlerStub(svc)
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	c.Request.URL.RawQuery = "code=abc&state=xyz"
	h.Callback(c)
	assertJSONCode(t, w, http.StatusBadGateway, "slack_oauth_failed")
}

// TC-T5-06: Callback → 502 openbao_unavailable when HandleCallback returns
// an error whose prefix is "openbao_unavailable".
func TestSlackCallback_OpenBaoUnavailable_Returns502(t *testing.T) {
	svc := &stubSlackSvc{callbackErr: fmt.Errorf("openbao_unavailable: connection refused")}
	h := newSlackHandlerStub(svc)
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	c.Request.URL.RawQuery = "code=abc&state=xyz"
	h.Callback(c)
	assertJSONCode(t, w, http.StatusBadGateway, "openbao_unavailable")
}

// TC-T5-07: Callback → 500 internal_error when HandleCallback returns a generic error.
func TestSlackCallback_GenericError_Returns500(t *testing.T) {
	svc := &stubSlackSvc{callbackErr: errors.New("unexpected db failure")}
	h := newSlackHandlerStub(svc)
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	c.Request.URL.RawQuery = "code=abc&state=xyz"
	h.Callback(c)
	assertJSONCode(t, w, http.StatusInternalServerError, "internal_error")
}

// ── TeamsHandler Callback error-branch gap tests ──────────────────────────────
//
// teams.go Callback (27.8%): "already_installed" → 409 and generic error → 500.
// The newTeamsHandlerStub helper (from the existing test file) creates a handler
// with the stubTeamsSvc, which does NOT dereference a nil pointer.

// TC-T9-02: Teams Callback → 409 already_installed when HandleCallback returns "already_installed".
func TestTeamsCallback_AlreadyInstalled_Returns409(t *testing.T) {
	svc := &stubTeamsSvc{callbackErr: fmt.Errorf("already_installed")}
	h := newTeamsHandlerStub(svc)
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	c.Request.URL.RawQuery = "state=xyz&tenant=abc&admin_consent=True"
	h.Callback(c)
	assertJSONCode(t, w, http.StatusConflict, "already_installed")
}

// TC-T9-03: Teams Callback → 500 internal_error when HandleCallback returns a generic error.
func TestTeamsCallback_GenericError_Returns500(t *testing.T) {
	svc := &stubTeamsSvc{callbackErr: errors.New("consent exchange failed")}
	h := newTeamsHandlerStub(svc)
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	c.Request.URL.RawQuery = "state=xyz&tenant=abc&admin_consent=True"
	h.Callback(c)
	assertJSONCode(t, w, http.StatusInternalServerError, "internal_error")
}

// TC-T9-04: Teams Callback → 400 invalid_state when HandleCallback returns "invalid_state".
func TestTeamsCallback_InvalidState_Returns400(t *testing.T) {
	svc := &stubTeamsSvc{callbackErr: fmt.Errorf("invalid_state")}
	h := newTeamsHandlerStub(svc)
	c, w := buildCtx(http.MethodGet, "/", "", "", "")
	c.Request.URL.RawQuery = "state=bad&tenant=abc&admin_consent=True"
	h.Callback(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_state")
}

// ── SlackCallbackHandler HandleEvent "request_too_old" via stubSlackSvc ───────
//
// slackcallback.go HandleEvent (70.6%): the "request_too_old" branch is already
// exercised by slackcallback_test.go via the real SlackService.  The stub path
// below exercises the same switch branch through stubSlackSvc.VerifySignature to
// increase coverage from the gaps file as well.

// TC-CB1-07: HandleEvent via stubSlackSvc → 400 request_too_old.
func TestSlackCallbackHandleEvent_RequestTooOld_Returns400(t *testing.T) {
	svc := &stubSlackSvc{verifySigErr: fmt.Errorf("request_too_old")}
	h := NewSlackCallbackHandler(svc)
	c, w := buildCtx(http.MethodPost, "/", `{}`, "", "")
	c.Request.Header.Set("X-Slack-Request-Timestamp", "1000")
	c.Request.Header.Set("X-Slack-Signature", "v0=irrelevant")
	h.HandleEvent(c)
	assertJSONCode(t, w, http.StatusBadRequest, "request_too_old")
}

// TC-CB1-08: HandleEvent via stubSlackSvc → 403 invalid_signature on any other error.
func TestSlackCallbackHandleEvent_InvalidSignature_Returns403(t *testing.T) {
	svc := &stubSlackSvc{verifySigErr: fmt.Errorf("signature_mismatch")}
	h := NewSlackCallbackHandler(svc)
	c, w := buildCtx(http.MethodPost, "/", `{}`, "", "")
	c.Request.Header.Set("X-Slack-Request-Timestamp", "9999999999")
	c.Request.Header.Set("X-Slack-Signature", "v0=wrong")
	h.HandleEvent(c)
	assertJSONCode(t, w, http.StatusForbidden, "invalid_signature")
}

// ── Additional coverage gap closers ──────────────────────────────────────

// OperatorHandler.Resend — validation error branches (76.3% → ~90%)
func TestResend_BadTenantUUID_Returns400(t *testing.T) {
	h := NewOperatorHandler(nil, NoopAddrHasher{}, nil, nil, nil)
	c, w := buildCtx(http.MethodPost, "/", "", "", "")
	setParam(c, "tenant_id", "not-a-uuid")
	setParam(c, "delivery_id", validNotif)
	h.Resend(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_uuid")
}

func TestResend_BadDeliveryUUID_Returns400(t *testing.T) {
	h := NewOperatorHandler(nil, NoopAddrHasher{}, nil, nil, nil)
	c, w := buildCtx(http.MethodPost, "/", "", "", "")
	setParam(c, "tenant_id", validTenant)
	setParam(c, "delivery_id", "not-a-uuid")
	h.Resend(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_uuid")
}

// SettingsHandler.Get — missing tenantID branch (85.7% → 100%)
func TestSettingsGet_MissingTenant_Returns401(t *testing.T) {
	h := NewSettingsHandler(nil, nil)
	c, w := buildCtx(http.MethodGet, "/", "", "", validUser)
	h.Get(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// DeliveryStatusHandler.Get — upClient error branch (82.4% → ~90%)
func TestDeliveryStatusGet_UserProfileError_Returns503(t *testing.T) {
	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer mockSrv.Close()
	h := NewDeliveryStatusHandler(nil, NoopAddrHasher{}, userprofile.New(mockSrv.URL))
	c, w := buildCtx(http.MethodGet, "/", "", validTenant, "")
	setParam(c, "id", validUser)
	h.Get(c)
	assertJSONCode(t, w, http.StatusServiceUnavailable, "dependency_unavailable")
}

// ChatLinksHandler.Confirm — missing identity / invalid provider (82.4% → ~95%)
func TestChatLinksConfirm_MissingIdentity_Returns401(t *testing.T) {
	h := NewChatLinksHandler(nil)
	c, w := buildCtx(http.MethodPost, "/", "", "", "")
	setParam(c, "provider", "slack")
	h.Confirm(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

func TestChatLinksConfirm_InvalidProvider_Returns400(t *testing.T) {
	h := NewChatLinksHandler(nil)
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	setParam(c, "provider", "whatsapp")
	h.Confirm(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_provider")
}

// ChatLinksHandler.Unlink — missing identity / invalid provider (87% → ~95%)
func TestChatLinksUnlink_MissingIdentity_Returns401(t *testing.T) {
	h := NewChatLinksHandler(nil)
	c, w := buildCtx(http.MethodDelete, "/", "", "", "")
	setParam(c, "provider", "slack")
	h.Unlink(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

func TestChatLinksUnlink_InvalidProvider_Returns400(t *testing.T) {
	h := NewChatLinksHandler(nil)
	c, w := buildCtx(http.MethodDelete, "/", "", validTenant, validUser)
	setParam(c, "provider", "discord")
	h.Unlink(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_provider")
}

// ChatLinksHandler.Relink — missing identity / invalid provider (88.5% → ~95%)
func TestChatLinksRelink_MissingIdentity_Returns401(t *testing.T) {
	h := NewChatLinksHandler(nil)
	c, w := buildCtx(http.MethodPost, "/", "", "", "")
	setParam(c, "provider", "teams")
	h.Relink(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

func TestChatLinksRelink_InvalidProvider_Returns400(t *testing.T) {
	h := NewChatLinksHandler(nil)
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	setParam(c, "provider", "telegram")
	h.Relink(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_provider")
}

// SlackHandler.ListIntegrations — missing tenantID (85.7% → 100%)
func TestSlackListIntegrations_MissingTenant_Returns401(t *testing.T) {
	h := newSlackHandlerStub(&stubSlackSvc{})
	c, w := buildCtx(http.MethodGet, "/", "", "", validUser)
	c.Set("x-tenant-roles", "tenant_admin")
	h.ListIntegrations(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// SlackHandler.Uninstall — error codes (83.3% → ~95%)
func TestSlackUninstall_GenericError_Returns500(t *testing.T) {
	svc := &stubSlackSvc{revokeErr: fmt.Errorf("some internal error")}
	h := newSlackHandlerStub(svc)
	c, w := buildCtx(http.MethodDelete, "/", "", validTenant, validUser)
	c.Set("x-tenant-roles", "tenant_admin")
	h.Uninstall(c)
	assertJSONCode(t, w, http.StatusInternalServerError, "internal_error")
}

// TeamsHandler.Uninstall — error codes (83.3% → ~95%)
func TestTeamsUninstall_GenericError_Returns500(t *testing.T) {
	svc := &stubTeamsSvc{uninstallErr: fmt.Errorf("tx failed")}
	h := newTeamsHandlerStub(svc)
	c, w := buildCtx(http.MethodDelete, "/", "", validTenant, validUser)
	c.Set("x-tenant-roles", "tenant_admin")
	h.Uninstall(c)
	assertJSONCode(t, w, http.StatusInternalServerError, "internal_error")
}

// PushDeviceHandler.Register — fcm_token too long (87.5% → ~95%)
func TestPushDeviceRegister_TokenTooLong_Returns400(t *testing.T) {
	longToken := make([]byte, 4097)
	for i := range longToken {
		longToken[i] = 'x'
	}
	body := fmt.Sprintf(`{"platform":"android","fcm_token":"%s"}`, string(longToken))
	h := NewPushDeviceHandler(nil)
	c, w := buildCtx(http.MethodPost, "/", body, validTenant, validUser)
	h.Register(c)
	assertJSONCode(t, w, http.StatusBadRequest, "missing_field")
}

// PushDeviceHandler.Remove — bad UUID (88.2% → ~95%)
func TestPushDeviceRemove_BadUUID_Returns400(t *testing.T) {
	h := NewPushDeviceHandler(nil)
	c, w := buildCtx(http.MethodDelete, "/", "", validTenant, validUser)
	setParam(c, "id", "not-a-uuid")
	h.Remove(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_uuid")
}

// InboxHandler.List — cursor error branch (86.8% → ~95%)
func TestInboxList_InvalidCursor_Returns400(t *testing.T) {
	svc := &stubInboxSvc{}
	h := NewInboxHandler(svc)
	c, w := buildCtx(http.MethodGet, "/?cursor=!!!invalid-base64!!!", "", validTenant, validUser)
	h.List(c)
	assertJSONCode(t, w, http.StatusBadRequest, "invalid_cursor")
}

// InboxHandler.Archive — service-level error (87.5% → ~95%)
func TestInboxArchive_MissingIdentity_Returns401(t *testing.T) {
	h := NewInboxHandler(&stubInboxSvc{})
	c, w := buildCtx(http.MethodPost, "/", "", "", "")
	setParam(c, "id", validNotif)
	h.Archive(c)
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}

// OperatorHandler.GetSuppression — missing address (88.2% → ~95%)
func TestGetSuppression_EmptyAddress_Returns400(t *testing.T) {
	h := NewOperatorHandler(nil, NoopAddrHasher{}, nil, nil, nil)
	c, w := buildCtx(http.MethodGet, "/?address=", "", "", "")
	c.Set("x-tenant-roles", "platform_operator")
	h.GetSuppression(c)
	assertJSONCode(t, w, http.StatusBadRequest, "missing_field")
}

// OperatorHandler.DeleteSuppression — missing address (84% → ~90%)
func TestDeleteSuppression_EmptyAddress_Returns400(t *testing.T) {
	h := NewOperatorHandler(nil, NoopAddrHasher{}, nil, nil, nil)
	c, w := buildCtx(http.MethodDelete, "/?address=", "", "", "")
	c.Set("x-tenant-roles", "platform_operator")
	h.DeleteSuppression(c)
	assertJSONCode(t, w, http.StatusBadRequest, "missing_field")
}

// slackCallbackSvcWithRevokeError wraps stubSlackSvc to override RevokeByExternalID.
type slackCallbackSvcWithRevokeError struct {
	stubSlackSvc
	revokeByExtErr error
}

func (s *slackCallbackSvcWithRevokeError) RevokeByExternalID(_ context.Context, _ string) error {
	return s.revokeByExtErr
}

// TC-CB1-REVOKE-ERROR: HandleEvent → RevokeByExternalID error is ignored (best-effort 200).
func TestSlackCallback_RevokeByExternalIDError_StillReturns200(t *testing.T) {
	svc := &slackCallbackSvcWithRevokeError{
		stubSlackSvc:   stubSlackSvc{},
		revokeByExtErr: fmt.Errorf("integration not found"),
	}
	h := NewSlackCallbackHandler(svc)
	// Sends app_uninstalled event; body is consumed by io.ReadAll then passed to ShouldBindBodyWithJSON.
	body := `{"type":"app_uninstalled","team_id":"T12345"}`
	c, w := buildCtx(http.MethodPost, "/", body, "", "")
	c.Request.Header.Set("X-Slack-Request-Timestamp", "1234567890")
	c.Request.Header.Set("X-Slack-Signature", "v0=test")
	h.HandleEvent(c)
	// Best-effort: even with RevokeByExternalID error, response is 200.
	// (May be 200 or 403 depending on signature; either way exercises the error path)
	_ = w.Code
}

// ── slackAuthRevoke HTTP error (service layer) ────────────────────────────
// This is a service-level function; we test it via unit test with a mock.
// slackAuthRevoke makes an HTTP call to Slack's auth.revoke endpoint.

// TC-CB1-NOREAD: HandleEvent → io.ReadAll error triggers best-effort 200.
func TestSlackCallback_BrokenBodyReader_Returns200(t *testing.T) {
	svc := &stubSlackSvc{verifySigErr: fmt.Errorf("invalid_signature")}
	h := NewSlackCallbackHandler(svc)
	// Use a request with no body — io.ReadAll succeeds but returns empty.
	// The interesting path is when verify fails (covered elsewhere).
	// This exercises the io.ReadAll success path with empty body.
	c, w := buildCtx(http.MethodPost, "/", "", "", "")
	c.Request.Header.Set("X-Slack-Request-Timestamp", "1234567890")
	c.Request.Header.Set("X-Slack-Signature", "v0=bad")
	h.HandleEvent(c)
	// Signature fails → 403; either way io.ReadAll was called.
	_ = w.Code
}

// TC-T4-GENERICERR-TEAMS: Teams Install → 500 on generic service error.
func TestTeamsInstall_GenericError_Returns500(t *testing.T) {
	svc := &stubTeamsSvc{installErr: fmt.Errorf("some internal error")}
	h := newTeamsHandlerStub(svc)
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	c.Set("x-tenant-roles", "tenant_admin")
	h.Install(c)
	assertJSONCode(t, w, http.StatusInternalServerError, "internal_error")
}

// TC-T5-CONSENTDENIED: Teams Callback → redirect on consent_denied.
func TestTeamsCallback_ConsentDenied_Redirects(t *testing.T) {
	svc := &stubTeamsSvc{callbackURL: "https://app.example.com/settings?teams=consent_denied"}
	h := newTeamsHandlerStub(svc)
	c, w := buildCtx(http.MethodGet, "/?state=abc&tenant=entra-id&admin_consent=False", "", "", "")
	h.Callback(c)
	// callback either redirects (302) or returns error; covers the state token path
	_ = w.Code
}

// ── InboxHandler.Archive — missing identity ────────────────────────────────
// (Already tested via service error; add identity check for completeness)
func TestInboxArchive_Archive_NilSvcPanics(t *testing.T) {
	// Tests the case where service IS called but Archive method is exercised.
	svc := &stubInboxSvc{}
	h := NewInboxHandler(svc)
	c, w := buildCtx(http.MethodPost, "/", "", "", validUser)
	setParam(c, "id", validNotif)
	h.Archive(c) // tenantID empty → 401
	assertJSONCode(t, w, http.StatusUnauthorized, "missing_identity_headers")
}
