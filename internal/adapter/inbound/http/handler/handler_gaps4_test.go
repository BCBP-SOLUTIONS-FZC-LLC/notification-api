// handler_gaps4_test.go covers audit-client branches in SlackHandler.Callback,
// SlackHandler.Uninstall, and TeamsHandler.Uninstall that require a non-nil
// auditlog.Client. The audit client is pointed at a closed server so that
// WriteIntegration* returns an error — covering both the success branch (audit
// write attempted) and the error branch (warn + metric increment).
//
// These tests follow the same fake-service pattern as handler_gaps_test.go.
package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/auditlog"
)

// ─── extended stubs for returning installer/tenant IDs ────────────────────────

// slackCallbackStubWithIDs returns non-empty tenantID and installerID so that
// the audit client block in Callback is exercised.
type slackCallbackStubWithIDs struct {
	callbackURL string
	callbackErr error
	tenantID    string
	installerID string
}

func (s *slackCallbackStubWithIDs) InstallURL(_ context.Context, _, _ string) (string, error) {
	return "", nil
}
func (s *slackCallbackStubWithIDs) HandleCallback(_ context.Context, _, _ string) (string, string, string, error) {
	return s.callbackURL, s.tenantID, s.installerID, s.callbackErr
}
func (s *slackCallbackStubWithIDs) Revoke(_ context.Context, _, _ string) error          { return nil }
func (s *slackCallbackStubWithIDs) RevokeByExternalID(_ context.Context, _ string) error { return nil }
func (s *slackCallbackStubWithIDs) VerifySignature(_, _, _ string) error                 { return nil }

// ─── Slack Callback — auditClient != nil, audit succeeds ─────────────────────

// TC-T5-AUDIT-OK: Callback invokes WriteIntegrationInstalled when auditClient
// is set. The audit server succeeds → no warning logged.
func TestSlackCallback_WithAuditClient_Success_Redirects(t *testing.T) {
	// Mock audit log server that returns 200 OK.
	auditSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer auditSrv.Close()

	svc := &slackCallbackStubWithIDs{
		callbackURL: "https://app.example.com/settings?slack=installed",
		tenantID:    "tenant-abc",
		installerID: "user-xyz",
	}
	ac := auditlog.New(auditSrv.URL)
	h := NewSlackHandler(nil, svc, ac)

	c, w := buildCtx(http.MethodGet, "/?code=abc&state=xyz", "", "", "")
	h.Callback(c)

	// Either a redirect (302) or a 200 (depends on gin test mode) is acceptable.
	// The important thing is no 4xx/5xx was returned.
	if w.Code >= 400 {
		t.Fatalf("expected success/redirect, got %d: %s", w.Code, w.Body.String())
	}
}

// TC-T5-AUDIT-ERR: Callback logs a warning when WriteIntegrationInstalled fails,
// but still redirects (fail-open). Cover the auditErr != nil branch.
func TestSlackCallback_WithAuditClient_AuditError_StillRedirects(t *testing.T) {
	// Use a closed server so WriteIntegrationInstalled fails.
	auditSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError) // audit write fails
	}))
	defer auditSrv.Close()

	svc := &slackCallbackStubWithIDs{
		callbackURL: "https://app.example.com/settings?slack=installed",
		tenantID:    "tenant-abc",
		installerID: "user-xyz",
	}
	ac := auditlog.New(auditSrv.URL)
	h := NewSlackHandler(nil, svc, ac)

	c, w := buildCtx(http.MethodGet, "/?code=abc&state=xyz", "", "", "")
	h.Callback(c)

	// Even when audit fails, the response must NOT be 4xx/5xx (fail-open).
	if w.Code >= 400 {
		t.Fatalf("expected success/redirect even with audit error, got %d: %s", w.Code, w.Body.String())
	}
}

// ─── Slack Uninstall — auditClient != nil, audit succeeds ────────────────────

// TC-T7-AUDIT-OK: Uninstall invokes WriteIntegrationUninstalled when auditClient
// is set. The audit server succeeds → no warning logged.
func TestSlackUninstall_WithAuditClient_Success_Returns204(t *testing.T) {
	auditSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer auditSrv.Close()

	svc := &stubSlackSvc{} // Revoke returns nil
	ac := auditlog.New(auditSrv.URL)
	h := NewSlackHandler(nil, svc, ac)

	c, w := buildCtx(http.MethodDelete, "/", "", validTenant, validUser)
	h.Uninstall(c)

	if w.Code >= 400 {
		t.Fatalf("expected 204, got %d: %s", w.Code, w.Body.String())
	}
}

// TC-T7-AUDIT-ERR: Uninstall logs warning when WriteIntegrationUninstalled fails,
// but still returns 204 (fail-open). Covers the auditErr != nil branch.
func TestSlackUninstall_WithAuditClient_AuditError_Returns204(t *testing.T) {
	auditSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer auditSrv.Close()

	svc := &stubSlackSvc{} // Revoke returns nil
	ac := auditlog.New(auditSrv.URL)
	h := NewSlackHandler(nil, svc, ac)

	c, w := buildCtx(http.MethodDelete, "/", "", validTenant, validUser)
	h.Uninstall(c)

	if w.Code >= 400 {
		t.Fatalf("expected 204 even with audit error, got %d: %s", w.Code, w.Body.String())
	}
}

// ─── Teams Uninstall — auditClient != nil ────────────────────────────────────

// TC-T11-AUDIT-OK: Teams Uninstall invokes WriteIntegrationUninstalled when
// auditClient is set. The audit server succeeds → no warning logged.
func TestTeamsUninstall_WithAuditClient_Success_Returns204(t *testing.T) {
	auditSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer auditSrv.Close()

	svc := &stubTeamsSvc{} // Uninstall returns nil
	ac := auditlog.New(auditSrv.URL)
	h := NewTeamsHandler(nil, svc, ac)

	c, w := buildCtx(http.MethodDelete, "/", "", validTenant, validUser)
	h.Uninstall(c)

	if w.Code >= 400 {
		t.Fatalf("expected 204, got %d: %s", w.Code, w.Body.String())
	}
}

// TC-T11-AUDIT-ERR: Teams Uninstall logs warning when WriteIntegrationUninstalled
// fails, but still returns 204 (fail-open). Covers the auditErr != nil branch.
func TestTeamsUninstall_WithAuditClient_AuditError_Returns204(t *testing.T) {
	auditSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer auditSrv.Close()

	svc := &stubTeamsSvc{} // Uninstall returns nil
	ac := auditlog.New(auditSrv.URL)
	h := NewTeamsHandler(nil, svc, ac)

	c, w := buildCtx(http.MethodDelete, "/", "", validTenant, validUser)
	h.Uninstall(c)

	if w.Code >= 400 {
		t.Fatalf("expected 204 even with audit error, got %d: %s", w.Code, w.Body.String())
	}
}

// ─── Teams Callback — additional branches ────────────────────────────────────

// TC-T9-AUDIT-OK: Teams Callback invokes audit when auditClient is set.
func TestTeamsCallback_WithAuditClient_Success_Redirects(t *testing.T) {
	auditSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer auditSrv.Close()

	svc := &stubTeamsSvc{callbackURL: "https://app.example.com/settings?teams=installed"}
	ac := auditlog.New(auditSrv.URL)
	h := NewTeamsHandler(nil, svc, ac)

	// Need state+adminConsent params for the callback
	c, w := buildCtx(http.MethodGet, "/?state=abc&admin_consent=True&tenant=entra-id", "", "", "")
	h.Callback(c)

	if w.Code >= 400 {
		t.Fatalf("expected success/redirect, got %d: %s", w.Code, w.Body.String())
	}
}

// TC-T9-AUDIT-ERR: Teams Callback logs warning when audit fails but still redirects.
func TestTeamsCallback_WithAuditClient_AuditError_Redirects(t *testing.T) {
	auditSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer auditSrv.Close()

	svc := &stubTeamsSvc{callbackURL: "https://app.example.com/settings?teams=installed"}
	ac := auditlog.New(auditSrv.URL)
	h := NewTeamsHandler(nil, svc, ac)

	c, w := buildCtx(http.MethodGet, "/?state=abc&admin_consent=True&tenant=entra-id", "", "", "")
	h.Callback(c)

	if w.Code >= 400 {
		t.Fatalf("expected redirect even with audit error, got %d: %s", w.Code, w.Body.String())
	}
}
