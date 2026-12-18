package handler

// codeErr is a sentinel error that wraps a machine-readable code string.
type codeErr struct{ code string }

func (e codeErr) Error() string { return e.code }

// errCode returns a typed error with the given code.
func errCode(code string) error { return codeErr{code: code} }

// isErrCode reports whether err carries the given code string.
func isErrCode(err error, code string) bool {
	if err == nil {
		return false
	}
	e, ok := err.(codeErr)
	return ok && e.code == code
}
