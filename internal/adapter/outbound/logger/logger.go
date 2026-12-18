// Package logger wraps platform-gincommon/v2's structured logger so the rest of
// the codebase has a stable import and the exact library package paths are
// changed in one place if the library API ever evolves.
//
// Log fields use map[string]interface{} per the port.Logger interface:
//
//	logger.FromContext(ctx).Warn("msg", map[string]interface{}{"key": val, "error": err.Error()})
//
// §15.3 / §11.4 — NEVER log: email addresses, FCM tokens, Slack/Teams tokens,
// Teams conversation references, Entra tenant IDs, trial reactivation URLs.
package logger

import (
	"context"

	gincommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/gincommon"
	glogger "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/logger"
	"github.com/gin-gonic/gin"
)

// Logger is the platform structured logger interface (alias for gincommon.Logger /
// port.Logger). Fields are map[string]interface{} — NOT zap.Field.
type Logger = gincommon.Logger

// FromContext returns the process-level structured logger.
//
// Note: platform-gincommon/v2 does not store the logger in the request context.
// Request metadata (trace_id, request_id) is propagated via OTel context, not
// via logger enrichment. Use Default() everywhere you need to log.
func FromContext(_ context.Context) Logger {
	l, _ := glogger.Default()
	return l
}

// FromGin returns the process-level structured logger from a gin.Context.
func FromGin(_ *gin.Context) Logger {
	l, _ := glogger.Default()
	return l
}

// New returns a structured logger for the given environment (development,
// staging, production).  Call once at startup in main() to warm the cache;
// subsequent calls to Default() return the same cached instance.
func New(env string) (Logger, error) {
	return glogger.NewLogger(env)
}
