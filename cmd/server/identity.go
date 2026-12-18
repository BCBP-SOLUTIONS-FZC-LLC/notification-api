package main

// loggerEnv maps the ENVIRONMENT value onto the token gincommon's logger
// understands: human-readable output for local/dev/test, production JSON
// otherwise. The resolved value is passed to metrics and tracing too so all
// three agree (§12).
func loggerEnv(env string) string {
	if IsDevLike(env) {
		return "dev"
	}
	return env
}
