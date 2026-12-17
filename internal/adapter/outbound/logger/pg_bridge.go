package logger

import pgdomain "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/domain"

// PGLogger bridges gincommon.Logger (fields map[string]interface{}) to the
// pgcommon domain.Logger interface (variadic domain.Field), so the pool's
// slow-query tracer uses the same structured logger as the rest of the service.
type PGLogger struct{ L Logger }

func (p PGLogger) Debug(msg string, fields ...pgdomain.Field) { p.log(p.L.Debug, msg, fields) }
func (p PGLogger) Info(msg string, fields ...pgdomain.Field)  { p.log(p.L.Info, msg, fields) }
func (p PGLogger) Warn(msg string, fields ...pgdomain.Field)  { p.log(p.L.Warn, msg, fields) }
func (p PGLogger) Error(msg string, fields ...pgdomain.Field) { p.log(p.L.Error, msg, fields) }

func (p PGLogger) log(fn func(string, map[string]interface{}), msg string, fields []pgdomain.Field) {
	if p.L == nil {
		return
	}
	m := make(map[string]interface{}, len(fields))
	for _, f := range fields {
		m[f.Key] = f.Value
	}
	fn(msg, m)
}
