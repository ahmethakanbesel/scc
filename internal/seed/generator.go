package seed

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/google/uuid"

	seg "github.com/ahmethakanbesel/smart-campaign-composer/internal/gen/segmentationapi"
)

var (
	trFirst = []string{"Ayşe", "Mehmet", "Fatma", "Mustafa", "Zeynep", "Ahmet", "Elif", "Emre", "Merve", "Can", "Selin", "Burak", "Deniz", "Ece", "Oğuz", "İrem", "Çağla", "Şule", "Gökhan", "Ümit"}
	trLast  = []string{"Yılmaz", "Kaya", "Demir", "Şahin", "Çelik", "Yıldız", "Aydın", "Öztürk", "Arslan", "Doğan", "Kılıç", "Aslan", "Koç", "Kurt", "Özdemir"}
	enFirst = []string{"Emma", "Oliver", "Sophia", "Liam", "Mia", "Noah", "Ava", "Lucas", "Isla", "Jack"}
	enLast  = []string{"Smith", "Clark", "Brown", "Taylor", "Wilson", "Evans", "Walker", "Hughes"}
	cities  = []struct {
		name   string
		weight int
	}{{"İstanbul", 35}, {"Ankara", 14}, {"İzmir", 11}, {"Bursa", 8}, {"Antalya", 8}, {"Adana", 6}, {"Konya", 5}, {"Gaziantep", 5}, {"Kayseri", 4}, {"Eskişehir", 4}}
	tiers    = []string{"bronze", "bronze", "bronze", "silver", "silver", "gold", "platinum"}
	products = []struct {
		name  string
		price float64
	}{{"Kablosuz Kulaklık", 1299.90}, {"Spor Ayakkabı", 2499.00}, {"Deri Ceket", 4899.00}, {"Akıllı Saat", 3599.50}, {"Sırt Çantası", 899.90}, {"Güneş Gözlüğü", 1199.00}, {"Kot Pantolon", 999.90}, {"Kahve Makinesi", 5299.00}}
)

// generator makes synthetic customers. Ids start at offset so tenants don't share customer ids (they
// could; the ids are per tenant).
type generator struct {
	rng    *rand.Rand
	now    time.Time
	offset uint64
}

func newGenerator(rng *rand.Rand, now time.Time, offset uint64) *generator {
	return &generator{rng: rng, now: now, offset: offset}
}

func (g *generator) pick(xs []string) string { return xs[g.rng.IntN(len(xs))] }

func (g *generator) city() string {
	n := g.rng.IntN(100)
	for _, c := range cities {
		if n < c.weight {
			return c.name
		}
		n -= c.weight
	}
	return cities[0].name
}

func (g *generator) uuid() uuid.UUID {
	var b [16]byte
	for i := range b {
		b[i] = byte(g.rng.UintN(256))
	}
	b[6] = (b[6] & 0x0f) | 0x40 // version 4: random
	b[8] = (b[8] & 0x3f) | 0x80
	return b
}

func ascii(s string) string {
	return strings.NewReplacer("ı", "i", "İ", "I", "ş", "s", "Ş", "S", "ğ", "g", "ü", "u", "Ü", "U", "ö", "o", "Ö", "O", "ç", "c", "Ç", "C").Replace(s)
}

// customer returns a profile, its events and its consent.
func (g *generator) customer(n uint64, eventsPer int) (seg.CustomerProfile, []seg.Event, []seg.ConsentChange) {
	id := g.offset + n
	lang, first, last := "tr", g.pick(trFirst), g.pick(trLast)
	if g.rng.IntN(100) < 20 {
		lang, first, last = "en", g.pick(enFirst), g.pick(enLast)
	}
	c := seg.CustomerProfile{
		CustomerId: id, FirstName: first, City: g.city(), Language: lang, Timezone: "Europe/Istanbul",
		SignupAt: g.now.Add(-time.Duration(g.rng.IntN(3*365*24)) * time.Hour),
	}
	tier := g.pick(tiers)
	c.LastName, c.LoyaltyTier = &last, &tier
	if g.rng.IntN(100) < 90 {
		email := strings.ToLower(ascii(first)+"."+ascii(last)) + fmt.Sprintf("%d@example.com", id)
		c.Email = &email
	}
	if g.rng.IntN(100) < 85 {
		phone := fmt.Sprintf("+90555%07d", id%10_000_000)
		c.Phone = &phone
	}
	if lang == "en" && g.rng.IntN(2) == 0 {
		c.Timezone = "Europe/London"
	}

	var events []seg.Event
	count := g.rng.IntN(2*eventsPer + 1)
	for range count {
		p := products[g.rng.IntN(len(products))]
		typ := seg.EventType("page_view")
		switch r := g.rng.IntN(100); {
		case r < 35:
			typ = "cart_add"
		case r < 50:
			typ = "purchase"
		}
		at := g.now.Add(-time.Duration(g.rng.IntN(120*24*60)) * time.Minute)
		price, qty := p.price, 1+g.rng.IntN(3)
		name := p.name
		events = append(events, seg.Event{EventId: g.uuid(), CustomerId: id, Type: typ, OccurredAt: at, Product: &name, Price: &price, Quantity: &qty})
	}

	var consent []seg.ConsentChange
	src := "signup"
	if g.rng.IntN(100) < 70 && c.Phone != nil {
		consent = append(consent, seg.ConsentChange{ChangeId: g.uuid(), CustomerId: id, Channel: "sms", Granted: true, Source: &src, ChangedAt: c.SignupAt})
	}
	if g.rng.IntN(100) < 80 && c.Email != nil {
		consent = append(consent, seg.ConsentChange{ChangeId: g.uuid(), CustomerId: id, Channel: "email", Granted: true, Source: &src, ChangedAt: c.SignupAt})
	}
	if len(consent) > 0 && g.rng.IntN(100) < 5 {
		withdrawn := consent[0]
		withdrawn.ChangeId, withdrawn.Granted = g.uuid(), false
		withdrawn.ChangedAt = withdrawn.ChangedAt.Add(30 * 24 * time.Hour)
		consent = append(consent, withdrawn)
	}
	return c, events, consent
}
