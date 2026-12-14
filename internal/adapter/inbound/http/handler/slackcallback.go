package handler

import (
	"io"
	"net/http"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/metrics"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/service"
	"github.com/gin-gonic/gin"
)

// SlackCallbackHandler covers CB-1 (POST /hooks/slack/events).
type SlackCallbackHandler struct {
	svc *service.SlackService
}

// NewSlackCallbackHandler creates a SlackCallbackHandler.
func NewSlackCallbackHandler(svc *service.SlackService) *SlackCallbackHandler {
	return &SlackCallbackHandler{svc: svc}
}

// HandleEvent handles POST /hooks/slack/events (CB-1).
// No JWT — identity is verified via Slack HMAC-SHA256 signature.
// All event types (including unhandled) return 200 to satisfy Slack's 3-second deadline.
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
			c.JSON(http.StatusBadRequest, gin.H{"code": "request_too_old"})
		default:
			metrics.CallbackTotal.WithLabelValues("slack", "unknown", "rejected").Inc()
			c.JSON(http.StatusForbidden, gin.H{"code": "invalid_signature"})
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
	if err := c.ShouldBindBodyWithJSON(&envelope); err != nil {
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
			// Log via context logger; always return 200 so Slack does not retry endlessly.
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
