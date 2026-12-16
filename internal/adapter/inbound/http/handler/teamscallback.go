package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/inbound/botframework"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/metrics"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/postgres"
	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/gin-gonic/gin"
)

// TeamsCallbackHandler covers CB-2 (POST /hooks/teams/messages).
type TeamsCallbackHandler struct {
	validator *botframework.Validator
	pool      *pgcommon.Pool
	chatRepo  *repo.ChatRepo
}

// NewTeamsCallbackHandler creates a TeamsCallbackHandler.
func NewTeamsCallbackHandler(validator *botframework.Validator, pool *pgcommon.Pool) *TeamsCallbackHandler {
	return &TeamsCallbackHandler{
		validator: validator,
		pool:      pool,
		chatRepo:  &repo.ChatRepo{},
	}
}

// HandleMessage handles POST /hooks/teams/messages (CB-2).
//
// Auth flow:
//  1. Extract Bearer token from Authorization header.
//  2. Validate Bot Framework JWT (RS256, iss=api.botframework.com, aud=BotAppID).
//  3. On valid token: process the activity type.
//  4. For conversationUpdate activities: store the ConversationReference to
//     chat_user_links.conversation_ref (§4.3.5) so the dispatcher can send proactive messages.
//
// @Summary      Teams Bot Framework webhook
// @Description  Receives Microsoft Teams Bot Framework activity payloads. Validates the Bearer JWT (RS256, iss=api.botframework.com). For conversationUpdate activities, stores the ConversationReference in chat_user_links so the dispatcher can send proactive messages. Always returns 200 — Bot Framework retries on non-200. No gateway auth.
// @Tags         callbacks
// @Accept       json
// @Produce      json
// @Param        Authorization  header  string  true  "Bearer token from Bot Framework"
// @Success      200  {object}  map[string]interface{}
// @Failure      401  {object}  map[string]string
// @Router       /hooks/teams/messages [post]
func (h *TeamsCallbackHandler) HandleMessage(c *gin.Context) {
	// 1. Extract the Bearer token.
	authHeader := c.GetHeader("Authorization")
	tokenString := strings.TrimPrefix(authHeader, "Bearer ")
	if tokenString == "" || tokenString == authHeader {
		problemJSON(c, http.StatusUnauthorized, "invalid_token", "missing Bearer token")
		return
	}

	// 2. Validate the Bot Framework JWT.
	if err := h.validator.ValidateToken(c.Request.Context(), tokenString); err != nil {
		metrics.CallbackTotal.WithLabelValues("teams", "unknown", "rejected").Inc()
		problemJSON(c, http.StatusUnauthorized, "invalid_token", err.Error())
		return
	}

	// 3. Parse the Bot Framework activity payload.
	var activity struct {
		Type       string `json:"type"`
		ActivityID string `json:"id"`
		ChannelID  string `json:"channelId"`
		ServiceURL string `json:"serviceUrl"`
		From       struct {
			ID          string `json:"id"`
			AadObjectID string `json:"aadObjectId"`
			Name        string `json:"name"`
		} `json:"from"`
		Conversation struct {
			ID               string `json:"id"`
			IsGroup          bool   `json:"isGroup"`
			ConversationType string `json:"conversationType"`
			TenantID         string `json:"tenantId"`
		} `json:"conversation"`
		Bot struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"bot"`
	}
	if err := c.ShouldBindJSON(&activity); err != nil {
		c.JSON(http.StatusOK, gin.H{}) // Bot Framework requires 200 even on parse errors
		return
	}

	// 4. For conversationUpdate: store the ConversationReference to chat_user_links
	// (LLD §4.3.5, resolved NA-OQ-2). The dispatcher uses serviceUrl, bot.id,
	// conversation.id, and channelId to send proactive messages.
	if activity.Type == "conversationUpdate" &&
		activity.From.AadObjectID != "" &&
		activity.Conversation.TenantID != "" {

		convRef, _ := json.Marshal(map[string]any{
			"activityId": activity.ActivityID,
			"channelId":  activity.ChannelID,
			"serviceUrl": activity.ServiceURL,
			"bot": map[string]any{
				"id":   activity.Bot.ID,
				"name": activity.Bot.Name,
			},
			"user": map[string]any{
				"id":          activity.From.ID,
				"name":        activity.From.Name,
				"aadObjectId": activity.From.AadObjectID,
			},
			"conversation": map[string]any{
				"id":               activity.Conversation.ID,
				"isGroup":          activity.Conversation.IsGroup,
				"conversationType": activity.Conversation.ConversationType,
				"tenantId":         activity.Conversation.TenantID,
			},
		})

		if err := h.storeConversationRef(
			c.Request.Context(),
			activity.Conversation.TenantID,
			activity.From.AadObjectID,
			convRef,
		); err != nil {
			// Best-effort — always return 200 to Teams regardless.
			_ = err
		}
	}

	// Always return 200 — Bot Framework retries on non-200.
	metrics.CallbackTotal.WithLabelValues("teams", activity.Type, "success").Inc()
	c.JSON(http.StatusOK, gin.H{})
}

// storeConversationRef looks up the Teams integration by Entra tenant ID, then
// upserts the ConversationReference onto the matching chat_user_links row.
// Step 1 runs without a GUC (tenant not yet known from the callback).
// Step 2 sets the GUC to the platform tenant ID before the write.
func (h *TeamsCallbackHandler) storeConversationRef(
	ctx context.Context,
	entraTeamID, aadObjectID string,
	convRef []byte,
) error {
	var ci *domain.ChatIntegration
	// No GUC — tenant ID not known yet; look up by external Entra tenant ID.
	if err := runInTxNoGUC(ctx, h.pool, func(ctx context.Context, tx pgcommon.Tx) error {
		found, err := h.chatRepo.GetIntegrationByExternalID(ctx, tx, "teams", entraTeamID)
		if err != nil {
			return err
		}
		ci = found
		return nil
	}); err != nil || ci == nil {
		return err
	}

	tenantIDStr := ci.TenantID.String()
	return runInTxTenantOnly(ctx, h.pool, tenantIDStr, func(ctx context.Context, tx pgcommon.Tx) error {
		return h.chatRepo.UpsertConversationRefByExternalUser(ctx, tx, ci.ID, aadObjectID, convRef)
	})
}
