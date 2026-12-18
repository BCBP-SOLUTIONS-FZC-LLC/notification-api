// Package auditlog provides a best-effort HTTP client for the IAM Audit Log
// AL-5 service. All writes are fire-and-forget: failures are logged by the
// caller but never surfaced to the end user.
package auditlog

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	gincommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/gincommon"
	"github.com/google/uuid"
)

const (
	auditEntryPath = "/api/v1/internal/audit-entries"

	// EntryTypeSuppressionRemoved is the entry type for O-3 DELETE.
	// Registered in iam-audit-log taxonomy.go rev 0.52.
	EntryTypeSuppressionRemoved = "email.suppression_removed"

	// Integration install/uninstall entry types for T-5/T-7/T-9/T-11.
	// Registered in iam-audit-log taxonomy.go rev 0.53.
	EntryTypeSlackInstalled   = "config.integration.slack.installed"
	EntryTypeSlackUninstalled = "config.integration.slack.uninstalled"
	EntryTypeTeamsInstalled   = "config.integration.teams.installed"
	EntryTypeTeamsUninstalled = "config.integration.teams.uninstalled"

	// systemUserID is notification-api's reserved x-user-id on all AL-5 calls.
	systemUserID = "00000000-0000-0000-0000-0000000000e1"

	idempotencyKeyHeader = "Idempotency-Key"

	defaultTimeout = 5 * time.Second
)

// auditActor matches iam-audit-log's actor object shape.
type auditActor struct {
	Type    string `json:"type"`
	ID      string `json:"id"`
	Display string `json:"display,omitempty"`
}

// auditTarget matches iam-audit-log's target object shape.
type auditTarget struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

// auditEntry is the AL-5 direct-write request body.
// GAP-FIX: previously the client used flat "actor_id" and "subject" fields;
// iam-audit-log requires nested actor/target objects and a top-level tenant_id.
type auditEntry struct {
	TenantID      string         `json:"tenant_id"`
	EntryType     string         `json:"entry_type"`
	Action        string         `json:"action"`
	Actor         auditActor     `json:"actor"`
	Target        auditTarget    `json:"target"`
	OccurredAt    time.Time      `json:"occurred_at"`
	SourceService string         `json:"source_service"`
	Metadata      map[string]any `json:"metadata,omitempty"`
}

// Client is a lightweight HTTP client for the IAM Audit Log service.
type Client struct {
	baseURL    string
	httpClient *http.Client
}

// New returns an audit log Client. baseURL is cfg.AuditLogBaseURL.
func New(baseURL string) *Client {
	return &Client{
		baseURL:    baseURL,
		httpClient: &http.Client{Timeout: defaultTimeout},
	}
}

// post sends one AL-5 entry. idemSeed is hashed into a stable UUID v5.
// GAP-FIX: previously sent "X-Caller-Role" header; iam-audit-log
// IdentityBridgeMiddleware reads x-user-id / x-tenant-id / x-tenant-roles.
func (c *Client) post(ctx context.Context, tenantID, idemSeed string, e auditEntry) (_ error) {
	var err error
	ctx, end := gincommon.StartSpan(ctx, "notification-api", "audit_log.post_entry",
		gincommon.WithSpanKind(gincommon.SpanKindClient),
		gincommon.WithSpanAttribute("peer.service", "iam-audit-log"),
		gincommon.WithSpanAttribute("audit.entry_type", e.EntryType),
	)
	defer func() { end(err) }()

	body, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("audit marshal: %w", err)
	}

	idemKey := uuid.NewSHA1(uuid.NameSpaceURL, []byte(idemSeed))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+auditEntryPath, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("audit request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-user-id", systemUserID)
	req.Header.Set("x-tenant-id", tenantID)
	req.Header.Set("x-tenant-roles", "notification-system")
	req.Header.Set(idempotencyKeyHeader, idemKey.String())
	gincommon.InjectTraceContext(ctx, req.Header)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("audit http: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 300 {
		err = fmt.Errorf("audit log returned %d for %s", resp.StatusCode, e.EntryType)
		return err
	}
	return nil
}

// WriteSettingsChanged posts config.tenant_setting.changed to AL-5.
// Called by T-2 after a successful settings upsert. Fail-open.
func (c *Client) WriteSettingsChanged(ctx context.Context, actorID, tenantID string) error {
	e := auditEntry{
		TenantID:      tenantID,
		EntryType:     "config.tenant_setting.changed",
		Action:        "update",
		Actor:         auditActor{Type: "user", ID: actorID},
		Target:        auditTarget{Type: "notification_settings", ID: tenantID},
		OccurredAt:    time.Now().UTC(),
		SourceService: "notification-api",
	}
	seed := fmt.Sprintf("settings:%s:%s:%d", actorID, tenantID, time.Now().Unix()/60)
	return c.post(ctx, tenantID, seed, e)
}

// WriteSuppressionRemoved posts email.suppression_removed to AL-5.
// Called by O-3 DELETE. Fail-open: 204 never gated on audit success.
func (c *Client) WriteSuppressionRemoved(
	ctx context.Context,
	actorID, tenantID string,
	addressHash []byte,
	reason string,
) error {
	hashHex := fmt.Sprintf("%x", addressHash)
	e := auditEntry{
		TenantID:      tenantID,
		EntryType:     EntryTypeSuppressionRemoved,
		Action:        "delete",
		Actor:         auditActor{Type: "user", ID: actorID},
		Target:        auditTarget{Type: "email_suppression", ID: hashHex},
		OccurredAt:    time.Now().UTC(),
		SourceService: "notification-api",
		Metadata:      map[string]any{"reason": reason},
	}
	seed := fmt.Sprintf("suppression:%s:%s:%d", actorID, hashHex, time.Now().Unix()/60)
	return c.post(ctx, tenantID, seed, e)
}

// WriteIntegrationInstalled posts config.integration.{provider}.installed to AL-5.
// Called after T-5 (Slack) or T-9 (Teams) OAuth callback completes.
func (c *Client) WriteIntegrationInstalled(ctx context.Context, provider, tenantID, installerID string) error {
	entryType := EntryTypeSlackInstalled
	if provider == "teams" {
		entryType = EntryTypeTeamsInstalled
	}
	e := auditEntry{
		TenantID:      tenantID,
		EntryType:     entryType,
		Action:        "install",
		Actor:         auditActor{Type: "user", ID: installerID},
		Target:        auditTarget{Type: "integration", ID: provider},
		OccurredAt:    time.Now().UTC(),
		SourceService: "notification-api",
	}
	seed := fmt.Sprintf("integration.install:%s:%s:%s:%d", provider, tenantID, installerID, time.Now().Unix()/60)
	return c.post(ctx, tenantID, seed, e)
}

// WriteIntegrationUninstalled posts config.integration.{provider}.uninstalled to AL-5.
// Called after T-7 (Slack) or T-11 (Teams) uninstall succeeds.
func (c *Client) WriteIntegrationUninstalled(ctx context.Context, provider, tenantID, adminUserID string) error {
	entryType := EntryTypeSlackUninstalled
	if provider == "teams" {
		entryType = EntryTypeTeamsUninstalled
	}
	e := auditEntry{
		TenantID:      tenantID,
		EntryType:     entryType,
		Action:        "uninstall",
		Actor:         auditActor{Type: "user", ID: adminUserID},
		Target:        auditTarget{Type: "integration", ID: provider},
		OccurredAt:    time.Now().UTC(),
		SourceService: "notification-api",
	}
	seed := fmt.Sprintf("integration.uninstall:%s:%s:%s:%d", provider, tenantID, adminUserID, time.Now().Unix()/60)
	return c.post(ctx, tenantID, seed, e)
}
