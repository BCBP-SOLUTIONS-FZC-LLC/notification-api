package unit

import (
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/logger"
	pgdomain "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/domain"
	"github.com/stretchr/testify/assert"
)

// ─── PGLogger ─────────────────────────────────────────────────────────────────
//
// All tests in this file cover internal/adapter/outbound/logger/pg_bridge.go,
// which had 0% test coverage prior to this file.

// stubLogger is a minimal in-memory Logger used to verify that PGLogger
// forwards the correct message and fields map.
type stubLogger struct {
	lastMethod string
	lastMsg    string
	lastFields map[string]interface{}
}

func (s *stubLogger) Debug(msg string, fields map[string]interface{}) {
	s.lastMethod = "Debug"
	s.lastMsg = msg
	s.lastFields = fields
}
func (s *stubLogger) Info(msg string, fields map[string]interface{}) {
	s.lastMethod = "Info"
	s.lastMsg = msg
	s.lastFields = fields
}
func (s *stubLogger) Warn(msg string, fields map[string]interface{}) {
	s.lastMethod = "Warn"
	s.lastMsg = msg
	s.lastFields = fields
}
func (s *stubLogger) Error(msg string, fields map[string]interface{}) {
	s.lastMethod = "Error"
	s.lastMsg = msg
	s.lastFields = fields
}

// ─── nil L dereference guard (structural note) ───────────────────────────────
//
// The nil-check in pg_bridge.go line 16 (`if p.L == nil { return }`) is
// structurally unreachable via the four public methods because those methods
// dereference p.L to extract a method value (p.L.Debug etc.) BEFORE passing
// it to p.log, causing a nil-pointer panic if L is nil. The nil guard protects
// only future callers of p.log that might pass fn=nil directly. Because it is
// not reachable from the public surface, we do not add a nil-L test here — doing
// so would assert that the code panics, which is correct but adds no productive
// branch coverage (the guarded lines remain unreachable).

// ─── happy-path: zero fields (loop body not entered) ─────────────────────────

func TestPGLogger_Debug_ZeroFields_ForwardsMessageAndEmptyMap(t *testing.T) {
	stub := &stubLogger{}
	p := logger.PGLogger{L: stub}

	p.Debug("debug-msg")

	assert.Equal(t, "Debug", stub.lastMethod)
	assert.Equal(t, "debug-msg", stub.lastMsg)
	assert.Equal(t, map[string]interface{}{}, stub.lastFields)
}

func TestPGLogger_Info_ZeroFields_ForwardsMessageAndEmptyMap(t *testing.T) {
	stub := &stubLogger{}
	p := logger.PGLogger{L: stub}

	p.Info("info-msg")

	assert.Equal(t, "Info", stub.lastMethod)
	assert.Equal(t, "info-msg", stub.lastMsg)
	assert.Equal(t, map[string]interface{}{}, stub.lastFields)
}

func TestPGLogger_Warn_ZeroFields_ForwardsMessageAndEmptyMap(t *testing.T) {
	stub := &stubLogger{}
	p := logger.PGLogger{L: stub}

	p.Warn("warn-msg")

	assert.Equal(t, "Warn", stub.lastMethod)
	assert.Equal(t, "warn-msg", stub.lastMsg)
	assert.Equal(t, map[string]interface{}{}, stub.lastFields)
}

func TestPGLogger_Error_ZeroFields_ForwardsMessageAndEmptyMap(t *testing.T) {
	stub := &stubLogger{}
	p := logger.PGLogger{L: stub}

	p.Error("error-msg")

	assert.Equal(t, "Error", stub.lastMethod)
	assert.Equal(t, "error-msg", stub.lastMsg)
	assert.Equal(t, map[string]interface{}{}, stub.lastFields)
}

// ─── happy-path: one field (loop body executed once) ─────────────────────────

func TestPGLogger_Debug_OneField_MapsKeyValue(t *testing.T) {
	stub := &stubLogger{}
	p := logger.PGLogger{L: stub}

	p.Debug("msg", pgdomain.Field{Key: "key1", Value: "val1"})

	assert.Equal(t, "Debug", stub.lastMethod)
	assert.Equal(t, "msg", stub.lastMsg)
	assert.Equal(t, map[string]interface{}{"key1": "val1"}, stub.lastFields)
}

func TestPGLogger_Info_OneField_MapsKeyValue(t *testing.T) {
	stub := &stubLogger{}
	p := logger.PGLogger{L: stub}

	p.Info("msg", pgdomain.Field{Key: "db", Value: "postgres"})

	assert.Equal(t, map[string]interface{}{"db": "postgres"}, stub.lastFields)
}

func TestPGLogger_Warn_OneField_MapsKeyValue(t *testing.T) {
	stub := &stubLogger{}
	p := logger.PGLogger{L: stub}

	p.Warn("slow query", pgdomain.Field{Key: "duration_ms", Value: 350})

	assert.Equal(t, map[string]interface{}{"duration_ms": 350}, stub.lastFields)
}

func TestPGLogger_Error_OneField_MapsKeyValue(t *testing.T) {
	stub := &stubLogger{}
	p := logger.PGLogger{L: stub}

	p.Error("query failed", pgdomain.Field{Key: "error", Value: "connection refused"})

	assert.Equal(t, map[string]interface{}{"error": "connection refused"}, stub.lastFields)
}

// ─── happy-path: multiple fields (loop iterates > 1) ─────────────────────────

func TestPGLogger_Debug_MultipleFields_AllEntriesInMap(t *testing.T) {
	stub := &stubLogger{}
	p := logger.PGLogger{L: stub}

	p.Debug("msg",
		pgdomain.Field{Key: "k1", Value: "v1"},
		pgdomain.Field{Key: "k2", Value: 42},
		pgdomain.Field{Key: "k3", Value: true},
	)

	assert.Equal(t, "Debug", stub.lastMethod)
	assert.Equal(t, map[string]interface{}{
		"k1": "v1",
		"k2": 42,
		"k3": true,
	}, stub.lastFields)
}

func TestPGLogger_Error_MultipleFields_AllEntriesInMap(t *testing.T) {
	stub := &stubLogger{}
	p := logger.PGLogger{L: stub}

	p.Error("pool error",
		pgdomain.Field{Key: "pool", Value: "app"},
		pgdomain.Field{Key: "latency_ms", Value: 1500},
	)

	assert.Equal(t, map[string]interface{}{
		"pool":       "app",
		"latency_ms": 1500,
	}, stub.lastFields)
}

// ─── table-driven sweep of all four methods ───────────────────────────────────

func TestPGLogger_AllMethods_TableDriven(t *testing.T) {
	fields := []pgdomain.Field{
		{Key: "k", Value: "v"},
	}

	tests := []struct {
		name       string
		call       func(p logger.PGLogger, stub *stubLogger)
		wantMethod string
	}{
		{
			name:       "Debug",
			call:       func(p logger.PGLogger, _ *stubLogger) { p.Debug("m", fields...) },
			wantMethod: "Debug",
		},
		{
			name:       "Info",
			call:       func(p logger.PGLogger, _ *stubLogger) { p.Info("m", fields...) },
			wantMethod: "Info",
		},
		{
			name:       "Warn",
			call:       func(p logger.PGLogger, _ *stubLogger) { p.Warn("m", fields...) },
			wantMethod: "Warn",
		},
		{
			name:       "Error",
			call:       func(p logger.PGLogger, _ *stubLogger) { p.Error("m", fields...) },
			wantMethod: "Error",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stub := &stubLogger{}
			p := logger.PGLogger{L: stub}
			tc.call(p, stub)
			assert.Equal(t, tc.wantMethod, stub.lastMethod)
			assert.Equal(t, "m", stub.lastMsg)
			assert.Equal(t, map[string]interface{}{"k": "v"}, stub.lastFields)
		})
	}
}
