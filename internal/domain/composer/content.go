package composer

// EmailLimits are the email field limits (FEATURES.md, F4).
var EmailLimits = map[string]int{"subject": 80, "preview": 140, "headline": 80, "button": 30, "body": 1200}

// EmailFields in display order.
var EmailFields = []string{"subject", "preview", "headline", "body", "button"}

// Piece is the content of one channel for one language and variant.
type Piece struct {
	Channel  string
	Fields   map[string]string
	Problems []Problem
}
