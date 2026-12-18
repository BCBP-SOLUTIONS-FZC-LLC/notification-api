//go:build postgres

package botframework

import (
	"crypto/rsa"
	"time"
)

// NewTestValidatorWithKey returns a Validator pre-loaded with one RSA public key.
// For use in postgres integration tests only. The validator's HTTP client is not
// used since the keys are pre-populated; no network calls are made during JWT
// verification unless the key expires (which it won't within a test).
func NewTestValidatorWithKey(botAppID, kid string, pub *rsa.PublicKey) *Validator {
	v := NewValidator(botAppID, "")
	v.mu.Lock()
	v.keys[kid] = pub
	v.fetchedAt = time.Now()
	v.mu.Unlock()
	return v
}
