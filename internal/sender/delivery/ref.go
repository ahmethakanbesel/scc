package delivery

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// RefSigner makes the reference sent with each message and returned in callbacks. It is signed by
// us, so a callback can name its tenant and message without trusting the provider's data.
type RefSigner struct{ key []byte }

// NewRefSigner returns a signer.
func NewRefSigner(key string) *RefSigner { return &RefSigner{key: []byte(key)} }

// ErrBadRef is returned for a reference we didn't make.
var ErrBadRef = errors.New("invalid message reference")

// Sign returns "<tenant>.<message>.<generation>.<mac>".
func (s *RefSigner) Sign(t tenant.ID, msg uuid.UUID, generation int) string {
	body := t.String() + "." + msg.String() + "." + strconv.Itoa(generation)
	return body + "." + s.mac(body)
}

// Parse checks a reference and returns its parts.
func (s *RefSigner) Parse(ref string) (tenantID, msg uuid.UUID, generation int, err error) {
	i := strings.LastIndex(ref, ".")
	if i < 0 || !hmac.Equal([]byte(ref[i+1:]), []byte(s.mac(ref[:i]))) {
		return uuid.Nil, uuid.Nil, 0, ErrBadRef
	}
	parts := strings.Split(ref[:i], ".")
	if len(parts) != 3 {
		return uuid.Nil, uuid.Nil, 0, ErrBadRef
	}
	tenantID, err1 := uuid.Parse(parts[0])
	msg, err2 := uuid.Parse(parts[1])
	generation, err3 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil || err3 != nil {
		return uuid.Nil, uuid.Nil, 0, ErrBadRef
	}
	return tenantID, msg, generation, nil
}

func (s *RefSigner) mac(body string) string {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(body))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))[:22]
}
