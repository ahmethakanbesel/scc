package httpapi

import (
	"context"
	"html"
	"sync"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/campaign"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/composer"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/senderclient"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/emailhtml"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/personalize"
)

// examples keeps the catalog's placeholder examples. The catalog is fixed while the services run, so
// it is read once, on first use; a failed read is tried again next time.
type examples struct {
	mu   sync.Mutex
	vars []composer.Variable
}

func (e *examples) get(ctx context.Context, seg Segmentation) []composer.Variable {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.vars == nil {
		if cat, err := seg.Catalog(ctx); err == nil {
			e.vars = cat.Variables
		}
	}
	return e.vars
}

// example fills a piece in as a customer would receive it, the way the sender renders it: the
// catalog's example customer and link, the plan's campaign values formatted for the language, and the
// SMS opt-out line. It returns nil when the catalog can't be read or a field doesn't parse.
func (s *Server) example(ctx context.Context, p campaign.Piece, cv composer.CampaignVars) map[string]string {
	vars := s.examples.get(ctx, s.seg)
	if vars == nil || len(p.Fields) == 0 {
		return nil
	}
	values, maxLens := map[string]string{}, map[string]int{}
	for _, v := range vars {
		maxLens[v.Name] = v.MaxLen
		if v.Source != "campaign" {
			values[v.Name] = v.Examples[p.Language]
		}
	}
	if cv.Discount != nil {
		values["discount"] = senderclient.Discount(p.Language, *cv.Discount)
	}
	values["coupon_code"] = cv.CouponCode
	if cv.ExpiryDate != "" {
		values["expiry_date"] = senderclient.Date(p.Language, cv.ExpiryDate)
	}
	out := map[string]string{}
	for name, text := range p.Fields {
		tpl, err := personalize.Parse(text)
		if err != nil {
			return nil
		}
		if emailhtml.IsHTML(text) {
			out[name] = tpl.RenderEscaped(values, maxLens, html.EscapeString)
		} else {
			out[name] = tpl.Render(values, maxLens)
		}
	}
	if p.Channel == "sms" {
		out["text"] += "\n" + personalize.SMSOptOut(p.Language)
	}
	return out
}
