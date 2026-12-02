package campaign_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/campaign"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/composer"
)

var now = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

func plan(tone string, discount int, variants ...composer.Variant) composer.Plan {
	return composer.Plan{Segment: json.RawMessage(`{"op":"and","conditions":[]}`), Channels: []string{"sms"}, Variants: variants, Tone: tone,
		CampaignVars: composer.CampaignVars{Discount: &discount}}
}

// ready returns a campaign whose pieces all passed their checks.
func ready(t *testing.T, p composer.Plan) *campaign.Campaign {
	t.Helper()
	c := campaign.New(uuid.New(), "b", []string{"tr"}, uuid.New(), now)
	if err := c.SetPlan(p, now); err != nil {
		t.Fatal(err)
	}
	for _, pc := range c.Pieces() {
		if err := c.SetPiece(pc.Key, map[string]string{"text": "x"}, nil, campaign.FromLLM, now); err != nil {
			t.Fatal(err)
		}
	}
	if c.Status() != campaign.Ready {
		t.Fatalf("status %s", c.Status())
	}
	return c
}

func TestPlanChangesKeepContentWhereTheyCan(t *testing.T) {
	a := composer.Variant{Key: "A", Angle: "urgency", Weight: 50}
	b := composer.Variant{Key: "B", Angle: "friendly", Weight: 50}
	base := plan("friendly", 30, a, b)
	segmentOnly := base
	segmentOnly.Segment = json.RawMessage(`{"op":"and","conditions":[{"field":"city","operator":"eq","value":"Ankara"}]}`)
	newTone := plan("formal", 30, a, b)
	newDiscount := plan("friendly", 40, a, b)
	c3 := composer.Variant{Key: "C", Angle: "loyalty", Weight: 20}
	moreVariants := plan("friendly", 30, composer.Variant{Key: "A", Angle: "urgency", Weight: 40}, composer.Variant{Key: "B", Angle: "friendly", Weight: 40}, c3)
	newAngle := plan("friendly", 30, a, composer.Variant{Key: "B", Angle: "loyalty", Weight: 50})

	tests := []struct {
		name       string
		next       composer.Plan
		wantStatus campaign.Status
		want       map[string]campaign.PieceStatus // variant → status
	}{
		{"segment only", segmentOnly, campaign.Ready, map[string]campaign.PieceStatus{"A": campaign.Valid, "B": campaign.Valid}},
		{"tone", newTone, campaign.Draft, map[string]campaign.PieceStatus{"A": campaign.Stale, "B": campaign.Stale}},
		{"discount", newDiscount, campaign.Draft, map[string]campaign.PieceStatus{"A": campaign.Stale, "B": campaign.Stale}},
		{"new variant", moreVariants, campaign.Draft, map[string]campaign.PieceStatus{"A": campaign.Valid, "B": campaign.Valid, "C": campaign.Pending}},
		{"new angle", newAngle, campaign.Draft, map[string]campaign.PieceStatus{"A": campaign.Valid, "B": campaign.Stale}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := ready(t, base)
			if err := c.Approve(uuid.New(), now); err != nil {
				t.Fatal(err)
			}
			if err := c.SetPlan(tt.next, now); err != nil {
				t.Fatal(err)
			}
			got := map[string]campaign.PieceStatus{}
			for _, p := range c.Pieces() {
				got[p.Variant] = p.Status
			}
			for v, want := range tt.want {
				if got[v] != want {
					t.Errorf("variant %s: %s, want %s", v, got[v], want)
				}
			}
			if c.Status() != tt.wantStatus || c.Approval() != nil {
				t.Errorf("status %s, approval %v; want %s and no approval", c.Status(), c.Approval(), tt.wantStatus)
			}
		})
	}
}

func TestHandover(t *testing.T) {
	id, other := uuid.New(), uuid.New()
	tests := []struct {
		name        string
		steps       func(c *campaign.Campaign) error
		wantErr     bool
		wantPending bool
		wantID      *uuid.UUID
	}{
		{"launched waits for the sender", func(*campaign.Campaign) error { return nil }, false, true, nil},
		{"handed over", func(c *campaign.Campaign) error { return c.HandedOver(id, now) }, false, false, &id},
		{"same dispatch twice", func(c *campaign.Campaign) error {
			if err := c.HandedOver(id, now); err != nil {
				return err
			}
			return c.HandedOver(id, now)
		}, false, false, &id},
		{"another dispatch", func(c *campaign.Campaign) error {
			if err := c.HandedOver(id, now); err != nil {
				return err
			}
			return c.HandedOver(other, now)
		}, true, false, &id},
		{"failed, then a late dispatch", func(c *campaign.Campaign) error {
			if err := c.HandoverFailed("handover_rejected", now); err != nil {
				return err
			}
			return c.HandedOver(id, now)
		}, true, false, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := ready(t, plan("friendly", 30, composer.Variant{Key: "A", Angle: "urgency", Weight: 100}))
			if err := c.Approve(uuid.New(), now); err != nil {
				t.Fatal(err)
			}
			if err := c.Launch(now); err != nil {
				t.Fatal(err)
			}
			err := tt.steps(c)
			if (err != nil) != tt.wantErr || c.HandingOver() != tt.wantPending || (c.DispatchID() == nil) != (tt.wantID == nil) ||
				(tt.wantID != nil && *c.DispatchID() != *tt.wantID) {
				t.Errorf("err %v, handing over %v, dispatch %v", err, c.HandingOver(), c.DispatchID())
			}
		})
	}
}

func TestLaunchNeedsApproval(t *testing.T) {
	c := ready(t, plan("friendly", 30, composer.Variant{Key: "A", Angle: "urgency", Weight: 100}))
	if err := c.Launch(now); err == nil || c.Status() != campaign.Ready {
		t.Errorf("Launch() of an unapproved campaign = %v, status %s", err, c.Status())
	}
}
