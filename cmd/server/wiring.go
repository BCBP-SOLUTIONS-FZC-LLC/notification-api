package main

import (
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/inbound/botframework"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/inbound/http/handler"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/inbound/http/router"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/auditlog"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/openbao"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/postgres"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/ses"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/userprofile"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/valkey"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/service"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-common/pkg/addr"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-common/pkg/catalog"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/redis/go-redis/v9"
)

// Redirect URIs registered with Slack and Teams (must match Helm values and
// provider console settings; LLD §5.4 T-5, T-9).
const (
	slackCallbackURI = "https://api.bcbpsolutions.com/integrations/slack/callback"
	teamsCallbackURI = "https://api.bcbpsolutions.com/integrations/teams/callback"
)

// adapters bundles the external-service clients that multiple handlers share.
type adapters struct {
	bao         *openbao.Client
	upClient    *userprofile.Client
	teamsVal    *botframework.Validator
	hasher      addrHasher
	auditClient *auditlog.Client
	sesDeleter  ses.Deleter
}

// addrHasher is the interface the handler layer expects for HMAC-SHA256
// address hashing (notification-common/pkg/addr, LLD §4.3.7, ES-2).
type addrHasher interface {
	Email(address string) []byte
}

// buildAdapters creates all external-service clients from cfg.
func buildAdapters(cfg *Config) (*adapters, error) {
	bao, err := openbao.New(cfg.OpenBaoAddr, cfg.OpenBaoToken)
	if err != nil {
		return nil, err
	}
	rawHasher, err := addr.NewHasher([]byte(cfg.AddrHMACKey))
	if err != nil {
		return nil, err
	}
	return &adapters{
		bao:         bao,
		upClient:    userprofile.New(cfg.UserProfileBaseURL),
		teamsVal:    botframework.NewValidator(cfg.TeamsBotAppID, cfg.TeamsOpenIDConfigURL),
		hasher:      &addrHasherWrapper{h: rawHasher},
		auditClient: auditlog.New(cfg.AuditLogBaseURL),
		// TODO: replace with real AWS SES v2 client once
		// aws-sdk-go-v2/service/sesv2 is added to go.mod (LLD §5.4 O-3).
		sesDeleter: ses.Deleter(ses.NoopDeleter{}),
	}, nil
}

// svcs holds every service instance so buildHandlers can compose them.
type svcs struct {
	inbox   *service.InboxService
	slack   *service.SlackService
	teams   *service.TeamsService
	sysSend *service.SystemSendService
}

// buildServices wires every service with concrete adapter implementations that
// satisfy the port interfaces. systemSendSvc is created first because slackSvc
// and teamsSvc inject it for the I-1 revocation path (LLD §5.4 CB-1, CB-2).
func buildServices(cfg *Config, pool *pgcommon.Pool, rdb *redis.Client, unread valkey.UnreadStore, ad *adapters) *svcs {
	// Concrete outbound adapters — all satisfy their respective port interfaces.
	tx := repo.NewTxRunner(pool)
	inboxRepo := &repo.InboxRepo{}
	chatRepo := &repo.ChatRepo{}
	outboxRepo := &repo.OutboxRepo{}
	unreadCache := unread // valkey.UnreadStore satisfies port.UnreadCache

	sysSend := service.NewSystemSendService(tx, inboxRepo, unreadCache, outboxRepo).
		SetAppBaseURL(cfg.AppBaseURL)

	slack := service.NewSlackService(tx, chatRepo, rdb, service.SlackConfig{
		ClientID:      cfg.SlackClientID,
		ClientSecret:  cfg.SlackClientSecret,
		SigningSecret: cfg.SlackSigningSecret,
		StateSecret:   cfg.SlackStateSecret,
		RedirectURI:   slackCallbackURI,
		AppBaseURL:    cfg.AppBaseURL,
		TokenURL:      cfg.SlackTokenURL,  // empty → real Slack API
		RevokeURL:     cfg.SlackRevokeURL, // empty → real Slack API
	}, ad.bao, sysSend)

	teams := service.NewTeamsService(tx, chatRepo, rdb, service.TeamsConfig{
		BotAppID:    cfg.TeamsBotAppID,
		StateSecret: cfg.SlackStateSecret,
		RedirectURI: teamsCallbackURI,
		AppBaseURL:  cfg.AppBaseURL,
	}, sysSend)

	inbox := service.NewInboxService(tx, inboxRepo, unreadCache, outboxRepo)

	return &svcs{
		inbox:   inbox,
		slack:   slack,
		teams:   teams,
		sysSend: sysSend,
	}
}

// buildHandlers creates every handler instance and returns the bundle that
// routes.Register expects (LLD §3, §5.3).
func buildHandlers(s *svcs, ad *adapters, pool *pgcommon.Pool) routes.Handlers {
	return routes.Handlers{
		Inbox:          handler.NewInboxHandler(s.inbox),
		PushDevice:     handler.NewPushDeviceHandler(pool),
		Channels:       handler.NewChannelsHandler(pool, ad.upClient, ad.hasher),
		ChatLinks:      handler.NewChatLinksHandler(pool),
		Catalog:        handler.NewCatalogHandler(catalogFn()),
		Settings:       handler.NewSettingsHandler(pool, ad.auditClient),
		Slack:          handler.NewSlackHandler(pool, s.slack, ad.auditClient),
		Teams:          handler.NewTeamsHandler(pool, s.teams, ad.auditClient),
		DeliveryStatus: handler.NewDeliveryStatusHandler(pool, ad.hasher, ad.upClient),
		SlackCallback:  handler.NewSlackCallbackHandler(s.slack),
		TeamsCallback:  handler.NewTeamsCallbackHandler(ad.teamsVal, pool),
		Operator:       handler.NewOperatorHandler(pool, ad.hasher, ad.auditClient, previewFn(), ad.sesDeleter),
		SystemSend:     handler.NewSystemSendHandler(s.sysSend),
	}
}

// catalogFn returns the handler function for A-1 (GET /api/v1/notification-types).
func catalogFn() func(locale string) []map[string]any {
	return func(locale string) []map[string]any {
		entries := catalog.PublicCatalog(locale)
		result := make([]map[string]any, len(entries))
		for i, e := range entries {
			result[i] = map[string]any{
				"code":             e.Code,
				"category":         e.Category,
				"urgency":          e.Urgency,
				"mandatory":        e.Mandatory,
				"default_channels": e.DefaultChannels,
				"label":            e.Label,
				"description":      e.Description,
			}
		}
		return result
	}
}

// previewFn returns the handler function for O-1 (template preview).
// TODO: replace stub with render.Renderer.RenderSample from notification-common/pkg/render.
func previewFn() func(typeCode, channel, locale string) (map[string]any, error) {
	return func(typeCode, channel, locale string) (map[string]any, error) {
		return map[string]any{"type_code": typeCode, "channel": channel, "locale": locale}, nil
	}
}

// addrHasherWrapper adapts addr.Hasher (Email returns ([]byte, error)) to the
// addrHasher interface (Email returns []byte). Hash errors yield a zeroed
// 32-byte slice — the suppression lookup will simply miss, not crash (ES-2).
type addrHasherWrapper struct{ h *addr.Hasher }

func (w *addrHasherWrapper) Email(address string) []byte {
	hash, err := w.h.Email(address)
	if err != nil {
		return make([]byte, 32)
	}
	return hash
}
