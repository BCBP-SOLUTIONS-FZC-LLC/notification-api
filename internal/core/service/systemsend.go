package service

import (
	"context"
	"fmt"
	"time"

	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	port "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/port"
	notifdomain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-common/pkg/domain"
	notifevents "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-common/pkg/notifevents"
	pgcomdomain "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/domain"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
)

// systemNamespace is the UUID v5 namespace for synthesised system-send event IDs.
var systemNamespace = uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8") // RFC 4122 DNS namespace

// SystemSendService handles POST /internal/v1/notifications/system (I-1).
// Only types with system_send:true in the catalog are accepted. Depends only
// on port interfaces — no concrete adapter types.
type SystemSendService struct {
	tx         port.TxRunner
	inboxRepo  port.InboxRepository
	outboxRepo port.OutboxRepository
	unread     port.UnreadCache
	appBaseURL string
}

// SetAppBaseURL sets the base URL used to construct deep links.
func (s *SystemSendService) SetAppBaseURL(url string) *SystemSendService {
	s.appBaseURL = url
	return s
}

// NewSystemSendService wires up a SystemSendService with port interfaces.
func NewSystemSendService(tx port.TxRunner, inboxRepo port.InboxRepository, unread port.UnreadCache, outboxRepo port.OutboxRepository) *SystemSendService {
	return &SystemSendService{
		tx:         tx,
		inboxRepo:  inboxRepo,
		outboxRepo: outboxRepo,
		unread:     unread,
	}
}

// systemSendTypes is the allowlist of type codes usable via I-1.
var systemSendTypes = map[string]bool{
	"tenant.integration_broken": true,
}

// Execute inserts one notifications row per recipient and writes the outbox event.
// Returns the count of rows written (or already existing via ON CONFLICT DO NOTHING).
func (s *SystemSendService) Execute(ctx context.Context, req domain.SystemSendRequest) (int, error) {
	if !systemSendTypes[req.TypeCode] {
		return 0, fmt.Errorf("invalid_type_code")
	}

	tenantIDStr := req.TenantID.String()
	accepted := 0

	// Compute batch-invariant values once: sourceEventID intentionally shared
	// across all recipients (it identifies the broadcast event, not each delivery).
	// now is computed once so all per-user rows share the same created_at minute
	// bucket — a loop spanning a minute boundary would otherwise produce duplicate
	// notifications on retry because created_at is part of the conflict key.
	seed := fmt.Sprintf("%s:%s", req.TypeCode, req.TenantID)
	sourceEventID := uuid.NewSHA1(systemNamespace, []byte(seed))
	now := time.Now().UTC().Truncate(time.Minute)
	title, body, deepLink := buildSystemView(req.TypeCode, req.Data, s.appBaseURL)

	for _, userID := range req.Recipients {
		notifID := uuid.NewSHA1(systemNamespace,
			[]byte(sourceEventID.String()+":"+userID.String()+":"+req.TypeCode))

		wrote, err := s.writeRecipient(ctx, tenantIDStr, req.TenantID, userID,
			notifID, sourceEventID, req.TypeCode, title, body, deepLink, now)
		if err != nil {
			return accepted, err
		}
		if wrote {
			accepted++
			// Use WithoutCancel so a client disconnect after the DB commit does
			// not silently skip the cache increment and leave the badge count stale.
			// Valkey drift is corrected by the notification-jobs cron (best-effort).
			_ = s.unread.Increment(context.WithoutCancel(ctx), tenantIDStr, userID.String())
		}
	}

	return accepted, nil
}

func (s *SystemSendService) writeRecipient(
	ctx context.Context,
	tenantIDStr string,
	tenantID, userID, notifID, sourceEventID uuid.UUID,
	typeCode, title, body, deepLink string,
	now time.Time,
) (bool, error) {
	var inserted bool

	gucCtx := pgcommon.WithGUCSet(ctx, pgcomdomain.GUCSet{TenantID: tenantIDStr, UserID: userID.String()})
	err := s.tx.RunInTx(gucCtx, func(ctx context.Context, tx pgcommon.Tx) error {
		var err error
		inserted, err = s.inboxRepo.InsertIfNew(ctx, tx, domain.InsertParams{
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
		base = "https://app.bcbpsolutions.com"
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
