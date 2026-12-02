package httpapi

import (
	"context"
	"html/template"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/unsubscribe"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// Suppressor records opt-outs in the sender.
type Suppressor interface {
	Suppress(ctx context.Context, customer uint64, channel, reason string) error
}

// Unsubscribe serves the public unsubscribe links: GET shows a confirmation, POST (the form, or a mail
// client's one-click request per RFC 8058) records the opt-out. No sign-in; the signed token is the
// proof, and the page shows no customer details (DECISIONS.md, 34).
type Unsubscribe struct {
	key      []byte
	sender   Suppressor
	perIP    rate.Limit
	mu       sync.Mutex
	limiters map[string]*ipLimiter
	now      func() time.Time
}

type ipLimiter struct {
	l    *rate.Limiter
	seen time.Time
}

// NewUnsubscribe returns the handler. perMinute limits requests per client IP.
func NewUnsubscribe(key string, sender Suppressor, perMinute int, now func() time.Time) *Unsubscribe {
	return &Unsubscribe{key: []byte(key), sender: sender, perIP: rate.Limit(float64(perMinute) / 60), limiters: map[string]*ipLimiter{}, now: now}
}

func (u *Unsubscribe) allow(r *http.Request) bool {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" { // set by Caddy in front of us
		ip = strings.TrimSpace(strings.Split(fwd, ",")[0])
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	now := u.now()
	for k, l := range u.limiters { // forget idle clients
		if now.Sub(l.seen) > 10*time.Minute {
			delete(u.limiters, k)
		}
	}
	l, ok := u.limiters[ip]
	if !ok {
		l = &ipLimiter{l: rate.NewLimiter(u.perIP, 5)}
		u.limiters[ip] = l
	}
	l.seen = now
	return l.l.AllowN(now, 1)
}

func (u *Unsubscribe) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	lang := "en"
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Accept-Language")), "tr") {
		lang = "tr"
	}
	text := pageText[lang]
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if !u.allow(r) {
		w.WriteHeader(http.StatusTooManyRequests)
		render(w, lang, text.Title, text.TooMany, "")
		return
	}
	token := strings.TrimPrefix(r.URL.Path, "/u/")
	tok, err := unsubscribe.Parse(u.key, token)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		render(w, lang, text.Title, text.Invalid, "")
		return
	}
	if r.Method == http.MethodGet {
		render(w, lang, text.Title, text.Confirm[tok.Channel], text.Button)
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	ctx := tenant.With(r.Context(), tenant.Trusted(tok.Tenant))
	if err := u.sender.Suppress(ctx, tok.Customer, tok.Channel, "link"); err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		render(w, lang, text.Title, text.Failed, "")
		return
	}
	render(w, lang, text.Title, text.Done[tok.Channel], "")
}

type texts struct {
	Title, Button, Invalid, Failed, TooMany string
	Confirm, Done                           map[string]string
}

var pageText = map[string]texts{
	"tr": {
		Title: "Abonelikten çık", Button: "Aboneliğimi iptal et",
		Confirm: map[string]string{"email": "Kampanya e-postalarını artık almak istemiyor musun?", "sms": "Kampanya SMS'lerini artık almak istemiyor musun?"},
		Done:    map[string]string{"email": "Tamam, artık kampanya e-postası göndermeyeceğiz.", "sms": "Tamam, artık kampanya SMS'i göndermeyeceğiz."},
		Invalid: "Bu bağlantı geçerli değil.", Failed: "Şu anda işlem yapılamadı. Lütfen biraz sonra tekrar dene.", TooMany: "Çok fazla istek. Lütfen biraz sonra tekrar dene.",
	},
	"en": {
		Title: "Unsubscribe", Button: "Unsubscribe me",
		Confirm: map[string]string{"email": "Don't want our campaign emails any more?", "sms": "Don't want our campaign text messages any more?"},
		Done:    map[string]string{"email": "Done. We won't send you campaign emails any more.", "sms": "Done. We won't send you campaign text messages any more."},
		Invalid: "This link isn't valid.", Failed: "We couldn't do that right now. Please try again in a moment.", TooMany: "Too many requests. Please try again in a moment.",
	},
}

var page = template.Must(template.New("u").Parse(`<!doctype html><html lang="{{.Lang}}"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><meta name="robots" content="noindex"><title>{{.Title}}</title>
<style>body{margin:0;min-height:100vh;display:grid;place-items:center;background:#f2f4f8;font-family:system-ui,sans-serif;color:#283146}
main{background:#fff;border:1px solid #e2e6ee;border-radius:4px;padding:32px;max-width:420px}h1{font-size:20px;margin:0 0 12px;color:#121a2e}
button{background:#5745db;color:#fff;border:0;border-radius:4px;padding:10px 18px;font-weight:600;cursor:pointer}</style></head>
<body><main><h1>{{.Title}}</h1><p>{{.Message}}</p>{{if .Button}}<form method="post"><button type="submit">{{.Button}}</button></form>{{end}}</main></body></html>`))

func render(w http.ResponseWriter, lang, title, message, button string) {
	_ = page.Execute(w, map[string]string{"Lang": lang, "Title": title, "Message": message, "Button": button})
}
