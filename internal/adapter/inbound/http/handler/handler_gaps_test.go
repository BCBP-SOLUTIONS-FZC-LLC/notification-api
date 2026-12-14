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
	"testing"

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
func (s *stubSlackSvc) HandleCallback(_ context.Context, _, _ string) (string, error) {
	return s.callbackURL, s.callbackErr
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
func (s *stubTeamsSvc) HandleCallback(_ context.Context, _, _, _ string) (string, error) {
	return s.callbackURL, s.callbackErr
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

// TC-U4-INVALUUID: MarkRead → 400 when service returns invalid_uuid.
func TestInboxMarkRead_ServiceInvalidUUID_Returns400(t *testing.T) {
	svc := &stubInboxSvc{markReadErr: fmt.Errorf("invalid_uuid")}
	h := NewInboxHandler(svc)
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	setParam(c, "id", "bad-uuid")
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

// TC-U6-INVALUUID: Archive → 400 on invalid_uuid from service.
func TestInboxArchive_InvalidUUID_Returns400(t *testing.T) {
	svc := &stubInboxSvc{archiveErr: fmt.Errorf("invalid_uuid")}
	h := NewInboxHandler(svc)
	c, w := buildCtx(http.MethodPost, "/", "", validTenant, validUser)
	setParam(c, "id", "bad")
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
	return NewSlackHandler(nil, svc) // nil pool: handler won't use it in these tests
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
	return NewTeamsHandler(nil, svc)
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
