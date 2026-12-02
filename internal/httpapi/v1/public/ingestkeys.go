package public

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	service "github.com/ahmethakanbesel/smart-campaign-composer/internal/service/ingestkey"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/ingestkey"
	api "github.com/ahmethakanbesel/smart-campaign-composer/internal/gen/publicapi"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/httpx"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/internaltoken"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// KeyHandlers are the ingest key use cases the server needs.
type KeyHandlers struct {
	keys *service.KeyService
}

// NewKeyHandlers returns the ingest key handler set.
func NewKeyHandlers(keys *service.KeyService) KeyHandlers {
	return KeyHandlers{keys: keys}
}

// ListIngestKeys lists the tenant's ingest keys.
func (s *Server) ListIngestKeys(ctx context.Context, _ api.ListIngestKeysRequestObject) (api.ListIngestKeysResponseObject, error) {
	t, a, err := actorFrom(ctx)
	if err != nil {
		return nil, err
	}
	keys, err := s.keys.List(ctx, t, a.Membership)
	if err != nil {
		return nil, err
	}
	out := api.ListIngestKeys200JSONResponse{Keys: make([]api.IngestKey, 0, len(keys))}
	for _, k := range keys {
		out.Keys = append(out.Keys, api.IngestKey{Id: k.ID, Name: k.Name, CreatedAt: k.CreatedAt, LastUsedAt: k.LastUsedAt, RevokedAt: k.RevokedAt})
	}
	return out, nil
}

// CreateIngestKey creates a key and shows it once.
func (s *Server) CreateIngestKey(ctx context.Context, req api.CreateIngestKeyRequestObject) (api.CreateIngestKeyResponseObject, error) {
	t, a, err := actorFrom(ctx)
	if err != nil {
		return nil, err
	}
	k, full, err := s.keys.Create(ctx, t, a.Membership, strings.TrimSpace(req.Body.Name))
	if err != nil {
		return nil, err
	}
	s.audit.Record(ctx, t, a.UserID, "ingest_key.created", "ingest_key", k.ID, nil)
	return api.CreateIngestKey201JSONResponse{Id: k.ID, Name: k.Name, Key: full, CreatedAt: k.CreatedAt}, nil
}

// RevokeIngestKey revokes a key.
func (s *Server) RevokeIngestKey(ctx context.Context, req api.RevokeIngestKeyRequestObject) (api.RevokeIngestKeyResponseObject, error) {
	t, a, err := actorFrom(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.keys.Revoke(ctx, t, a.Membership, req.KeyId); err != nil {
		return nil, err
	}
	s.audit.Record(ctx, t, a.UserID, "ingest_key.revoked", "ingest_key", req.KeyId, nil)
	return api.RevokeIngestKey204Response{}, nil
}

// VerifyIngestKey serves POST /internal/ingest-keys/verify (contracts/api-internal.yaml). It answers
// with a short-lived tenant token, never a tenant id.
func VerifyIngestKey(keys *service.KeyService, signer *internaltoken.Signer, ttl time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if _, err := signer.VerifyService(token); err != nil {
			httpx.WriteError(w, http.StatusUnauthorized, "unauthenticated", nil)
			return
		}
		var body struct {
			Key string `json:"key"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_request", nil)
			return
		}
		tenantID, id, err := keys.Verify(r.Context(), body.Key)
		if errors.Is(err, ingestkey.ErrInvalidKey) {
			httpx.WriteError(w, http.StatusUnauthorized, "invalid_ingest_key", nil)
			return
		}
		if err != nil {
			httpx.WriteError(w, http.StatusInternalServerError, "internal", nil)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"key_id": id, "token": signer.Sign(tenant.Trusted(tenantID), "api"), "expires_in": int(ttl.Seconds()),
		})
	})
}
