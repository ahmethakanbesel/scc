package public

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	schema "github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/schema/api"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/campaign"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/migrate"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/testinfra"
	repository "github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/idempotency"
)

func TestIdempotency(t *testing.T) {
	ctx := context.Background()
	p := testinfra.StartPostgres(t)
	if err := migrate.Postgres(ctx, p.OwnerURL("api"), schema.Migrations(), slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	tn, user := uuid.New(), uuid.New()
	owner, err := pgx.Connect(ctx, p.OwnerURL("api"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = owner.Close(ctx) }()
	if _, err := owner.Exec(ctx, `INSERT INTO tenants (id, slug, name) VALUES ($1, 'acme', 'A')`, tn); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `INSERT INTO users (id, email, name, password_hash) VALUES ($1, 'u@example.com', 'U', 'x')`, user); err != nil {
		t.Fatal(err)
	}
	db, err := pg.Open(ctx, p.AppURL("api"), 4, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	calls := 0
	fail := false
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		if fail {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"n":` + string(rune('0'+calls)) + `}`))
	})
	mw := NewIdempotency(repository.NewStore(db), time.Hour, time.Now, slog.New(slog.DiscardHandler), prometheus.NewRegistry()).Wrap(handler)
	send := func(key, body string) *httptest.ResponseRecorder {
		rctx := tenant.With(ctx, tenant.Trusted(tn))
		rctx = context.WithValue(rctx, actorKey, campaign.Actor{UserID: user})
		req := httptest.NewRequestWithContext(rctx, http.MethodPost, "/api/t/acme/campaigns", strings.NewReader(body))
		req.Header.Set("Idempotency-Key", key)
		rec := httptest.NewRecorder()
		mw.ServeHTTP(rec, req)
		return rec
	}

	first, again := send("k1", `{"brief":"a"}`), send("k1", `{"brief":"a"}`)
	if calls != 1 || again.Code != http.StatusCreated || again.Body.String() != first.Body.String() || again.Header().Get("Idempotent-Replayed") != "true" {
		t.Errorf("repeat: calls=%d code=%d body=%q", calls, again.Code, again.Body.String())
	}
	if rec := send("k1", `{"brief":"b"}`); rec.Code != http.StatusUnprocessableEntity || calls != 1 {
		t.Errorf("same key, other request: %d, calls=%d", rec.Code, calls)
	}
	fail = true
	send("k2", `{}`)
	fail = false
	if rec := send("k2", `{}`); rec.Code != http.StatusCreated || calls != 3 {
		t.Errorf("a server error should not be stored: %d, calls=%d", rec.Code, calls)
	}
}
