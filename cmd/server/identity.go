package main

import "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/config"

// loggerEnv maps the ENVIRONMENT value onto the token gincommon's logger
// understands: human-readable output for local/dev/test, production JSON
// otherwise. The resolved value is passed to metrics and tracing too so all
// three agree (§12).
func loggerEnv(env string) string {
	if config.IsDevLike(env) {
		return "dev"
	}
	return env
}
