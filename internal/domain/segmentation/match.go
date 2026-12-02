package segmentation

import (
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Fold lowers s and removes accents, treating the Turkish dotted and dotless i as plain i, so
// "istanbul", "ISTANBUL" and "İstanbul" compare equal.
func Fold(s string) string {
	s = strings.NewReplacer("İ", "i", "I", "i", "ı", "i").Replace(strings.TrimSpace(s))
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	out, _, err := transform.String(t, s)
	if err != nil {
		out = s
	}
	return strings.ToLower(out)
}

// MatchEnum returns the catalog spelling of s among values.
func MatchEnum(values []string, s string) (string, bool) {
	f := Fold(s)
	for _, v := range values {
		if Fold(v) == f {
			return v, true
		}
	}
	return "", false
}

// Suggest returns the value closest to s when it is within two edits, or "".
func Suggest(values []string, s string) string {
	f := []rune(Fold(s))
	best, bestDist := "", 3
	for _, v := range values {
		if d := distance(f, []rune(Fold(v))); d < bestDist {
			best, bestDist = v, d
		}
	}
	return best
}

func distance(a, b []rune) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}
