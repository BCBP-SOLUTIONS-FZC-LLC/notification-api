package handler

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/logger"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/metrics"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/port"
	"github.com/gin-gonic/gin"
)

// SlackCallbackHandler covers CB-1 (POST /hooks/slack/events).
type SlackCallbackHandler struct {
	svc port.SlackService
}

// NewSlackCallbackHandler creates a SlackCallbackHandler.
func NewSlackCallbackHandler(svc port.SlackService) *SlackCallbackHandler {
	return &SlackCallbackHandler{svc: svc}
}

// HandleEvent handles POST /hooks/slack/events (CB-1).
// No JWT — identity is verified via Slack HMAC-SHA256 signature.
// All event types (including unhandled) return 200 to satisfy Slack's 3-second deadline.
//
// @Summary      Slack Events API webhook
// @Description  Receives Slack Events API payloads. Verifies the HMAC-SHA256 signature using X-Slack-Signature and X-Slack-Request-Timestamp headers. Handles URL verification challenges, app_uninstalled and tokens_revoked events. All other event types are acknowledged with 200 to meet Slack's 3-second response requirement. No gateway auth.
// @Tags         callbacks
// @Accept       json
// @Produce      json
// @Param        X-Slack-Request-Timestamp  header  string  true  "Unix timestamp from Slack"
// @Param        X-Slack-Signature          header  string  true  "v0=HMAC-SHA256 signature from Slack"
// @Success      200  {object}  map[string]interface{}
// @Failure      400  {object}  map[string]string
// @Failure      403  {object}  map[string]string
// @Router       /hooks/slack/events [post]
func (h *SlackCallbackHandler) HandleEvent(c *gin.Context) {
	timestamp := c.GetHeader("X-Slack-Request-Timestamp")
	signature := c.GetHeader("X-Slack-Signature")

	rawBody, err := io.ReadAll(c.Request.Body)
	if err != nil {
		metrics.CallbackTotal.WithLabelValues("slack", "unknown", "error").Inc()
		c.JSON(http.StatusOK, gin.H{}) // still return 200 to Slack
		return
	}

	if err := h.svc.VerifySignature(timestamp, string(rawBody), signature); err != nil {
		switch err.Error() {
		case "request_too_old":
			metrics.CallbackTotal.WithLabelValues("slack", "unknown", "rejected").Inc()
			problemJSON(c, http.StatusBadRequest, "request_too_old", "request timestamp is too old")
		default:
			metrics.CallbackTotal.WithLabelValues("slack", "unknown", "rejected").Inc()
			problemJSON(c, http.StatusForbidden, "invalid_signature", "HMAC signature verification failed")
		}
		return
	}

	// Parse the event envelope.
	var envelope struct {
		Type      string `json:"type"`
		Challenge string `json:"challenge"`
		TeamID    string `json:"team_id"`
		Event     struct {
			Type string `json:"type"`
		} `json:"event"`
	}
	if err := json.Unmarshal(rawBody, &envelope); err != nil {
		metrics.CallbackTotal.WithLabelValues("slack", "unknown", "error").Inc()
		c.JSON(http.StatusOK, gin.H{})
		return
	}

	// URL verification handshake.
	if envelope.Type == "url_verification" {
		metrics.CallbackTotal.WithLabelValues("slack", "url_verification", "success").Inc()
		c.JSON(http.StatusOK, gin.H{"challenge": envelope.Challenge})
		return
	}

	// Revocation events.
	eventType := envelope.Type
	if envelope.Event.Type != "" {
		eventType = envelope.Event.Type
	}
	if envelope.Type == "app_uninstalled" || envelope.Event.Type == "tokens_revoked" {
		if err := h.svc.RevokeByExternalID(c.Request.Context(), envelope.TeamID); err != nil {
			// Always return 200 so Slack does not retry endlessly, but log the
			// failure with the team ID so ops can identify un-revoked credentials.
			logger.FromGin(c).Warn("slack revocation failed — bot token may still be active",
				map[string]interface{}{"team_id": envelope.TeamID, "error": err.Error()})
			metrics.CallbackTotal.WithLabelValues("slack", eventType, "error").Inc()
		} else {
			metrics.CallbackTotal.WithLabelValues("slack", eventType, "success").Inc()
		}
		c.JSON(http.StatusOK, gin.H{})
		return
	}

	// All other event types: acknowledge.
	metrics.CallbackTotal.WithLabelValues("slack", eventType, "success").Inc()
	c.JSON(http.StatusOK, gin.H{})
}
