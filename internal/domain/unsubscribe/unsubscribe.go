// Package unsubscribe makes and checks the signed tokens in email unsubscribe links (DECISIONS.md, 3).
// The sender puts them in every email; the api's public endpoint accepts them without a sign-in. A
// token names the tenant, customer, channel and campaign, and can't be forged without the key.
package unsubscribe

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"

	"github.com/google/uuid"
)

// Token is what an unsubscribe link carries.
type Token struct {
	Tenant   uuid.UUID
	Customer uint64
	Channel  string
	Campaign uuid.UUID
}

// ErrInvalid is returned for a token that is malformed or badly signed.
var ErrInvalid = errors.New("invalid unsubscribe token")

var channels = []string{"sms", "email"}

const payloadLen = 16 + 8 + 1 + 16

// Sign returns the token as URL-safe text.
func Sign(key []byte, t Token) string {
	b := make([]byte, payloadLen, payloadLen+16)
	copy(b, t.Tenant[:])
	binary.BigEndian.PutUint64(b[16:], t.Customer)
	for i, ch := range channels {
		if ch == t.Channel {
			b[24] = byte(i)
		}
	}
	copy(b[25:], t.Campaign[:])
	b = append(b, mac(key, b)...)
	return base64.RawURLEncoding.EncodeToString(b)
}

// Parse checks a token.
func Parse(key []byte, s string) (Token, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(b) != payloadLen+16 || int(b[24]) >= len(channels) {
		return Token{}, ErrInvalid
	}
	if !hmac.Equal(b[payloadLen:], mac(key, b[:payloadLen])) {
		return Token{}, ErrInvalid
	}
	var t Token
	copy(t.Tenant[:], b[:16])
	t.Customer = binary.BigEndian.Uint64(b[16:24])
	t.Channel = channels[b[24]]
	copy(t.Campaign[:], b[25:41])
	return t, nil
}

func mac(key, payload []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write(payload)
	return m.Sum(nil)[:16]
}
