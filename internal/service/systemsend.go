package service

import (
	"context"
	"fmt"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/postgres"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/valkey"
	notifdomain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-common/pkg/domain"
	notifevents "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-common/pkg/notifevents"
	pgcomdomain "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/domain"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// systemNamespace is the UUID v5 namespace for synthesised system-send event IDs.
// Using the DNS namespace with a fixed seed makes the ID deterministic across retries.
var systemNamespace = uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8") // RFC 4122 DNS namespace

// SystemSendRequest is the validated body for I-1.
type SystemSendRequest struct {
	TypeCode   string
	TenantID   uuid.UUID
	Recipients []uuid.UUID
	Data       map[string]any
}

// SystemSendService handles POST /internal/v1/notifications/system (I-1).
// Only types with system_send:true in the catalog are accepted.
type SystemSendService struct {
	pool       *pgcommon.Pool
	inboxRepo  *repo.InboxRepo
	outboxRepo *repo.OutboxRepo
	unread     valkey.UnreadStore
	appBaseURL string
}

// SetAppBaseURL sets the base URL used to construct deep links in system-send
// notifications (e.g. https://app.bcbpsolutions.com). If not set, falls back
// to https://app.bcbpsolutions.com.
func (s *SystemSendService) SetAppBaseURL(url string) *SystemSendService {
	s.appBaseURL = url
	return s
}

// NewSystemSendService wires up a SystemSendService.
func NewSystemSendService(pool *pgcommon.Pool, unread valkey.UnreadStore, outboxRepo *repo.OutboxRepo) *SystemSendService {
	return &SystemSendService{
		pool:       pool,
		inboxRepo:  &repo.InboxRepo{},
		outboxRepo: outboxRepo,
		unread:     unread,
	}
}

// systemSendTypes is the allowlist of type codes that may be used via I-1.
// At MVP: only tenant.integration_broken (HLD §8.6).
var systemSendTypes = map[string]bool{
	"tenant.integration_broken": true,
}

// Execute inserts one notifications row per recipient and writes the outbox event.
// Returns the count of rows written (or already existing via ON CONFLICT DO NOTHING).
func (s *SystemSendService) Execute(ctx context.Context, req SystemSendRequest) (int, error) {
	if !systemSendTypes[req.TypeCode] {
		return 0, fmt.Errorf("invalid_type_code")
	}

	tenantIDStr := req.TenantID.String()
	accepted := 0

	for _, userID := range req.Recipients {
		// Derive a deterministic source event ID so retries are idempotent.
		seed := fmt.Sprintf("%s:%s", req.TypeCode, req.TenantID)
		sourceEventID := uuid.NewSHA1(systemNamespace, []byte(seed))

		notifID := uuid.NewSHA1(systemNamespace,
			[]byte(sourceEventID.String()+":"+userID.String()+":"+req.TypeCode))

		now := time.Now().UTC()
		title, body, deepLink := buildSystemView(req.TypeCode, req.Data, s.appBaseURL)

		wrote, err := s.writeRecipient(ctx, tenantIDStr, req.TenantID, userID,
			notifID, sourceEventID, req.TypeCode, title, body, deepLink, now)
		if err != nil {
			return accepted, err
		}
		if wrote {
			accepted++
			_ = s.unread.Increment(ctx, tenantIDStr, userID.String())
		}
	}

	return accepted, nil
}

func (s *SystemSendService) writeRecipient(
	ctx context.Context,
	tenantIDStr string,
	tenantID uuid.UUID,
	userID, notifID, sourceEventID uuid.UUID,
	typeCode, title, body, deepLink string,
	now time.Time,
) (bool, error) {
	var inserted bool

	gucCtx := pgcommon.WithGUCSet(ctx, pgcomdomain.GUCSet{TenantID: tenantIDStr, UserID: userID.String()})
	err := pgcommon.RunInTx(gucCtx, s.pool, pgx.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		inserted, err = s.inboxRepo.InsertIfNew(ctx, tx, repo.InsertParams{
			ID:            notifID,
			TenantID:      tenantID,
			UserID:        userID,
			TypeCode:      typeCode,
			SourceEventID: sourceEventID,
			CollapseKey:   typeCode,
			Title:         title,
			Body:          body,
			DeepLink:      deepLink,
			CreatedAt:     now,
		})
		if err != nil || !inserted {
			return err
		}

		// Build NotificationCreated envelope and enqueue it in the same transaction.
		n := notifdomain.Notification{
			ID:            notifID,
			TenantID:      tenantID,
			UserID:        userID,
			TypeCode:      typeCode,
			Urgency:       notifdomain.UrgencyNormal,
			SourceEventID: sourceEventID,
			CollapseKey:   typeCode,
			CollapseCount: 1,
			Title:         title,
			Body:          body,
			DeepLink:      deepLink,
			CreatedAt:     now,
		}
		env, err := notifevents.NewNotificationCreated(n)
		if err != nil {
			return err
		}
		return s.outboxRepo.EnqueueEvent(ctx, tx, env)
	})
	return inserted, err
}

func buildSystemView(typeCode string, data map[string]any, appBaseURL string) (title, body, deepLink string) {
	base := appBaseURL
	if base == "" {
		base = "https://app.bcbpsolutions.com" // fallback for tests / local dev
	}
	switch typeCode {
	case "tenant.integration_broken":
		provider, _ := data["provider"].(string)
		title = "Integration disconnected"
		body = fmt.Sprintf("Your %s integration has been disconnected. Please reinstall it in Settings.", provider)
		deepLink = base + "/settings/integrations"
	default:
		title = "System notification"
		body = ""
		deepLink = base + "/"
	}
	return
}
