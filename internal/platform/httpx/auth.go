package httpx

import (
	"net/http"
	"strings"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// TokenVerifier turns a bearer token into a tenant.
type TokenVerifier interface {
	Verify(token string) (tenant.ID, string, error)
}

// RequireTenant authenticates every request with a bearer token and puts its tenant in the context.
// Paths in public are served without a token.
func RequireTenant(v TokenVerifier, public ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for _, p := range public {
				if r.URL.Path == p {
					next.ServeHTTP(w, r)
					return
				}
			}
			token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			if !ok {
				WriteError(w, http.StatusUnauthorized, "unauthenticated", nil)
				return
			}
			t, _, err := v.Verify(token)
			if err != nil {
				WriteError(w, http.StatusUnauthorized, "unauthenticated", nil)
				return
			}
			next.ServeHTTP(w, r.WithContext(tenant.With(r.Context(), t)))
		})
	}
}

// WriteError writes the shared error body: {"code": …, "params": …}.
func WriteError(w http.ResponseWriter, status int, code string, params map[string]any) {
	body := map[string]any{"code": code}
	if len(params) > 0 {
		body["params"] = params
	}
	writeJSON(w, status, body)
}

// Chain applies middlewares so that the first one runs first.
func Chain(h http.Handler, mws ...func(http.Handler) http.Handler) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}
