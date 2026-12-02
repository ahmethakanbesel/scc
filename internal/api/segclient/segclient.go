// Package segclient calls the segmentation service. Each call carries a signed internal token with the
// tenant from the context (DECISIONS.md, 32).
package segclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/composer"
	seg "github.com/ahmethakanbesel/smart-campaign-composer/internal/gen/segmentationapi"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/internaltoken"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

var _ composer.RuleChecker = (*Client)(nil)

// Client is the segmentation client.
type Client struct {
	api *seg.ClientWithResponses
}

// New returns a client for baseURL.
func New(baseURL string, signer *internaltoken.Signer, hc *http.Client) (*Client, error) {
	api, err := seg.NewClientWithResponses(baseURL,
		seg.WithHTTPClient(hc),
		seg.WithRequestEditorFn(func(ctx context.Context, req *http.Request) error {
			t, err := tenant.From(ctx)
			if err != nil {
				return err
			}
			req.Header.Set("Authorization", "Bearer "+signer.Sign(t, "api"))
			return nil
		}))
	if err != nil {
		return nil, err
	}
	return &Client{api: api}, nil
}

// StatusError is an unexpected response.
type StatusError struct {
	Op     string
	Status int
	Body   string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("segmentation %s: status %d: %s", e.Op, e.Status, e.Body)
}

func unexpected(op string, r *http.Response, body []byte) error {
	return &StatusError{Op: op, Status: r.StatusCode, Body: string(body)}
}

// Catalog returns the catalog for the composer.
func (c *Client) Catalog(ctx context.Context) (composer.Catalog, error) {
	resp, err := c.api.GetCatalogWithResponse(ctx)
	if err != nil {
		return composer.Catalog{}, err
	}
	if resp.JSON200 == nil {
		return composer.Catalog{}, unexpected("catalog", resp.HTTPResponse, resp.Body)
	}
	out := composer.Catalog{RuleSchema: resp.JSON200.RuleSchema}
	for _, f := range resp.JSON200.Fields {
		cf := composer.Field{Name: f.Name, Type: string(f.Type), Operators: f.Operators, Description: f.Description, Windowed: f.Windowed}
		if f.Values != nil {
			cf.Values = *f.Values
		}
		out.Fields = append(out.Fields, cf)
	}
	for _, v := range resp.JSON200.Variables {
		out.Variables = append(out.Variables, composer.Variable{Name: v.Name, Source: string(v.Source), MaxLen: v.MaxLen, Examples: v.Examples, Description: v.Description})
	}
	return out, nil
}

// CheckRule validates a rule and returns it normalized.
func (c *Client) CheckRule(ctx context.Context, rule json.RawMessage) (json.RawMessage, []composer.Problem, error) {
	var body seg.Rule
	if err := json.Unmarshal(rule, &body); err != nil {
		return nil, []composer.Problem{{Code: "not_object", Message: "segment must be an object"}}, nil //nolint:nilerr // a check result
	}
	resp, err := c.api.ValidateRuleWithResponse(ctx, seg.ValidateRuleJSONRequestBody{Rule: body})
	if err != nil {
		return nil, nil, err
	}
	if resp.JSON200 == nil {
		return nil, nil, unexpected("validate", resp.HTTPResponse, resp.Body)
	}
	return result(*resp.JSON200)
}

func result(r seg.ValidationResult) (json.RawMessage, []composer.Problem, error) {
	if !r.Valid {
		problems := make([]composer.Problem, 0, len(r.Problems))
		for _, p := range r.Problems {
			cp := composer.Problem{Path: p.Path, Code: p.Code, Message: p.Message}
			if p.Params != nil {
				cp.Params = *p.Params
			}
			problems = append(problems, cp)
		}
		return nil, problems, nil
	}
	normalized, err := json.Marshal(r.Rule)
	return normalized, nil, err
}

// Reach is a preview result.
type Reach struct {
	Total, SMS, Email int64
	Both              int64 // reachable on both channels
	ByLanguage        map[string]int64
	Samples           []seg.Sample
	AsOf              time.Time
}

// Preview returns a rule's reach, or the rule's problems.
func (c *Client) Preview(ctx context.Context, rule json.RawMessage) (Reach, []composer.Problem, error) {
	var body seg.Rule
	if err := json.Unmarshal(rule, &body); err != nil {
		return Reach{}, []composer.Problem{{Code: "not_object", Message: "segment must be an object"}}, nil //nolint:nilerr // a check result
	}
	resp, err := c.api.PreviewRuleWithResponse(ctx, seg.PreviewRuleJSONRequestBody{Rule: body})
	if err != nil {
		return Reach{}, nil, err
	}
	switch {
	case resp.JSON200 != nil:
		p := resp.JSON200
		return Reach{Total: p.Total, SMS: p.SmsReach, Email: p.EmailReach, Both: p.BothReach, ByLanguage: p.ByLanguage, Samples: p.Samples, AsOf: p.AsOf}, nil, nil
	case resp.JSON422 != nil:
		_, problems, err := result(*resp.JSON422)
		return Reach{}, problems, err
	}
	return Reach{}, nil, unexpected("preview", resp.HTTPResponse, resp.Body)
}
