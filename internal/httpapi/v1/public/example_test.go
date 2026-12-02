package public

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"testing"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/client/segmentation"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/campaign"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/composer"
)

// catalogOnly serves the catalog's placeholder examples, or fails when err is set.
type catalogOnly struct{ err error }

func (c catalogOnly) Catalog(context.Context) (composer.Catalog, error) {
	ex := func(tr, en string) map[string]string { return map[string]string{"tr": tr, "en": en} }
	return composer.Catalog{Variables: []composer.Variable{
		{Name: "first_name", Source: "customer", MaxLen: 20, Examples: ex("Ayşe", "Ayşe")},
		{Name: "last_cart_product", Source: "customer", MaxLen: 30, Examples: ex("Kablosuz Kulaklık", "Wireless Headphones")},
		{Name: "discount", Source: "campaign", MaxLen: 4, Examples: ex("%30", "30%")},
		{Name: "coupon_code", Source: "campaign", MaxLen: 16, Examples: ex("SEPET30", "SEPET30")},
		{Name: "expiry_date", Source: "campaign", MaxLen: 12, Examples: ex("7 Aralık", "Dec 7")},
		{Name: "link", Source: "system", MaxLen: 21, Examples: ex("https://s.demo/a1B2c3", "https://s.demo/a1B2c3")},
	}}, c.err
}

func (catalogOnly) Preview(context.Context, json.RawMessage) (segmentation.Reach, []composer.Problem, error) {
	return segmentation.Reach{}, nil, nil
}

func TestExample(t *testing.T) {
	discount := 40
	vars := composer.CampaignVars{Discount: &discount, CouponCode: "SEPET40", ExpiryDate: "2026-12-07"}
	tests := []struct {
		name  string
		seg   catalogOnly
		piece campaign.Piece
		want  map[string]string
	}{
		{
			name:  "SMS with the plan's discount and the opt-out line",
			piece: campaign.Piece{Key: campaign.Key{Channel: "sms", Language: "tr", Variant: "A"}, Fields: map[string]string{"text": `{{ first_name | default: "Merhaba" }}, {{ last_cart_product }} için {{ discount }} indirim: {{ link }}`}},
			want:  map[string]string{"text": "Ayşe, Kablosuz Kulaklık için %40 indirim: https://s.demo/a1B2c3\nÇıkış: RET yaz, 3434'e gönder"},
		},
		{
			name: "email in English, values escaped in an HTML body",
			piece: campaign.Piece{Key: campaign.Key{Channel: "email", Language: "en", Variant: "A"}, Fields: map[string]string{
				"subject": "{{ discount }} off until {{ expiry_date }}", "body": "<p>Code <b>{{ coupon_code }}</b></p>",
			}},
			want: map[string]string{"subject": "40% off until Dec 7", "body": "<p>Code <b>SEPET40</b></p>"},
		},
		{
			name:  "no catalog, no example",
			seg:   catalogOnly{err: errors.New("down")},
			piece: campaign.Piece{Key: campaign.Key{Channel: "sms", Language: "tr", Variant: "A"}, Fields: map[string]string{"text": "Merhaba {{ link }}"}},
			want:  nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &Server{seg: tt.seg}
			if got := s.example(context.Background(), tt.piece, vars); !maps.Equal(got, tt.want) {
				t.Errorf("example() = %q, want %q", got, tt.want)
			}
		})
	}
}
