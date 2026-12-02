package segmentation

import "time"

// Reach is the size of a rule's audience at a point in time.
type Reach struct {
	Total      int64
	SMS        int64 // with SMS consent and a phone number
	Email      int64 // with email consent and an address
	Both       int64 // reachable on both channels (DECISIONS.md, 41)
	ByLanguage map[string]int64
	Samples    []Sample
	AsOf       time.Time
	Cached     bool
}

// Sample is a matching customer shown as an example. It never goes to the LLM.
type Sample struct {
	CustomerID uint64
	FirstName  string
	City       string
	Language   string
}
