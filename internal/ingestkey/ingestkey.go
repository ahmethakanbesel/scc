// Package ingestkey makes and parses tenant ingest keys: scc_ik_<id>_<secret> (DECISIONS.md, 34). Only
// a hash of the secret is stored. Shared by the api (which stores and checks keys), the seed and the
// simulator (which use the dev keys).
package ingestkey

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strings"
)

const prefix = "scc_ik_"

// ErrMalformed is returned for text that isn't an ingest key.
var ErrMalformed = errors.New("malformed ingest key")

const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

func random(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b) // crypto/rand never fails
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b)
}

// New returns a new key: its id, the full key to show once, and the hash to store.
func New() (id, key, hash string) {
	id, secret := random(12), random(32)
	return id, prefix + id + "_" + secret, Hash(secret)
}

// Parse splits a key into its id and secret.
func Parse(key string) (id, secret string, err error) {
	rest, ok := strings.CutPrefix(key, prefix)
	if !ok {
		return "", "", ErrMalformed
	}
	id, secret, ok = strings.Cut(rest, "_")
	if !ok || len(id) != 12 || len(secret) < 32 {
		return "", "", ErrMalformed
	}
	return id, secret, nil
}

// Hash is what is stored for a secret.
func Hash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// Matches compares a secret with a stored hash in constant time.
func Matches(secret, hash string) bool {
	return subtle.ConstantTimeCompare([]byte(Hash(secret)), []byte(hash)) == 1
}

// Dev returns the deterministic key a dev or test stack uses for a tenant, derived from the internal
// secret, so the seed and the simulator agree without sharing a file. Never used in prod.
func Dev(internalSecret, tenantSlug string) (id, key string) {
	m := hmac.New(sha256.New, []byte(internalSecret))
	m.Write([]byte("ingest-key|" + tenantSlug))
	sum := hex.EncodeToString(m.Sum(nil))
	id = "dev" + sum[:9]
	return id, prefix + id + "_" + sum[9:41]
}
