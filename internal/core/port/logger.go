// Package port defines the inbound and outbound ports for notification-api.
// Inbound ports are service interfaces called by HTTP handlers.
// Outbound ports are repository and external-service interfaces called by services.
// The Logger interface decouples service code from the platform-gincommon logger
// implementation; both satisfy this interface without an adapter.
package port

// Logger is the structured logging port used throughout the service.
// It matches platform-gincommon's own Logger shape exactly so the
// single Zap-backed logger built via gincommon/logger.NewLogger satisfies it
// directly — no wrapper needed (identical to commercial-entailment's pattern).
type Logger interface {
	Debug(msg string, fields map[string]any)
	Info(msg string, fields map[string]any)
	Warn(msg string, fields map[string]any)
	Error(msg string, fields map[string]any)
}
