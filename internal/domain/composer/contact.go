package composer

import (
	"regexp"
	"strings"
	"unicode"
)

// Content reaches thousands of customers, so it may not carry a link or contact detail of its own:
// the tracked {{ link }} is the only link, and customer contact data never goes into a message. A
// brief or revision instruction that smuggles in "verify your account at …" is caught here, whatever
// the model did with it. The patterns are deliberately simple; they look at the raw field text, so
// placeholder defaults ({{ first_name | default: "…" }}) are checked too.
var (
	emailRe = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}`)
	urlRe   = regexp.MustCompile(`(?i:\b(?:https?://|www\.))\S+` +
		// A domain followed by a path, whatever the top-level domain. Top-level domains must be
		// lowercase, so a missing space after a full stop ("Hurry.Shop now") isn't taken for one.
		`|\b[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[a-z]{2,24}/\S*` +
		// a bare domain with a common or abused top-level domain
		`|\b[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.(?:com|net|org|info|biz|io|co|me|ly|tr|app|dev|link|site|online|shop|store|click|xyz|top|live|club|gl|to|cc|ru|cn|example)\b`)
	// A run of digits joined only by spaces, dashes, parentheses or a leading "+". Dates and prices
	// use dots and commas, so they never form one run.
	digitRunRe = regexp.MustCompile(`\+?\(?\d[\d \-()]*\d`)
)

// minPhoneDigits is the shortest number we treat as a phone number (Turkish call-centre numbers
// such as "444 1 234" have seven digits).
const minPhoneDigits = 7

// ContactProblems reports literal web addresses, email addresses and phone numbers in text.
func ContactProblems(path, text string) []Problem {
	var out []Problem
	for _, m := range emailRe.FindAllString(text, -1) {
		out = append(out, NewProblem(path, CodeEmailNotAllowed, "remove the email address "+m+"; content never contains contact details", map[string]any{"value": m}))
	}
	rest := emailRe.ReplaceAllString(text, " ")
	for _, m := range urlRe.FindAllString(rest, -1) {
		out = append(out, NewProblem(path, CodeURLNotAllowed, "remove the web address "+m+"; {{ link }} is the only link a message may contain", map[string]any{"value": m}))
	}
	for _, m := range digitRunRe.FindAllString(rest, -1) {
		if countDigits(m) >= minPhoneDigits {
			m = strings.TrimSpace(m)
			out = append(out, NewProblem(path, CodePhoneNotAllowed, "remove the phone number "+m+"; content never contains contact details", map[string]any{"value": m}))
		}
	}
	return out
}

func countDigits(s string) int {
	n := 0
	for _, r := range s {
		if unicode.IsDigit(r) {
			n++
		}
	}
	return n
}
