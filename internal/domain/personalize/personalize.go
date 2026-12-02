// Package personalize implements the small part of Liquid that content may use (DECISIONS.md, 11):
// {{ variable }} and {{ variable | default: "text" }}. No loops, no conditions. The api uses it to check
// lengths at every variable's maximum; the sender uses it to render messages.
package personalize

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Template is parsed content.
type Template struct {
	parts []part
}

type part struct {
	text   string // literal text, when name is empty
	name   string
	def    string
	hasDef bool
	offset int // byte offset of the tag in the source
	end    int // byte offset just after the tag
}

// ParseError points at a broken tag.
type ParseError struct {
	Offset int
	Code   string // unclosed_tag, invalid_tag
	Tag    string
}

func (e *ParseError) Error() string {
	return fmt.Sprintf("%s at character %d: %q", e.Code, e.Offset, e.Tag)
}

var tagRe = regexp.MustCompile(`^\{\{\s*([a-z][a-z0-9_]*)\s*(?:\|\s*default:\s*"([^"{}]*)"\s*)?\}\}$`)

// Parse parses s. Liquid statements ({% … %}) are not part of the subset and are rejected.
func Parse(s string) (*Template, error) {
	if i := strings.Index(s, "{%"); i >= 0 {
		return nil, &ParseError{Offset: utf8.RuneCountInString(s[:i]), Code: "invalid_tag", Tag: "{%"}
	}
	t := &Template{}
	rest, offset := s, 0
	for {
		i := strings.Index(rest, "{{")
		if i < 0 {
			if strings.Contains(rest, "}}") {
				j := strings.Index(rest, "}}")
				return nil, &ParseError{Offset: utf8.RuneCountInString(s[:offset+j]), Code: "invalid_tag", Tag: "}}"}
			}
			if rest != "" {
				t.parts = append(t.parts, part{text: rest})
			}
			return t, nil
		}
		if i > 0 {
			t.parts = append(t.parts, part{text: rest[:i]})
		}
		j := strings.Index(rest[i:], "}}")
		if j < 0 {
			return nil, &ParseError{Offset: utf8.RuneCountInString(s[:offset+i]), Code: "unclosed_tag", Tag: rest[i:]}
		}
		tag := rest[i : i+j+2]
		m := tagRe.FindStringSubmatch(tag)
		if m == nil {
			return nil, &ParseError{Offset: utf8.RuneCountInString(s[:offset+i]), Code: "invalid_tag", Tag: tag}
		}
		t.parts = append(t.parts, part{name: m[1], def: m[2], hasDef: strings.Contains(tag, "default:"), offset: offset + i, end: offset + i + j + 2})
		offset += i + j + 2
		rest = rest[i+j+2:]
	}
}

// Variables lists the variable names used, in order of first use.
func (t *Template) Variables() []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range t.parts {
		if p.name != "" && !seen[p.name] {
			seen[p.name] = true
			out = append(out, p.name)
		}
	}
	return out
}

// MaxLen returns the length in characters when every variable renders at its maximum (or its default,
// when that is longer). Variables missing from maxLens count as zero; callers check them first.
func (t *Template) MaxLen(maxLens map[string]int) int {
	n := 0
	for _, p := range t.parts {
		if p.name == "" {
			n += utf8.RuneCountInString(p.text)
			continue
		}
		n += max(maxLens[p.name], utf8.RuneCountInString(p.def))
	}
	return n
}

// Render fills in vars. An empty or missing value uses the default. Values longer than their maximum
// are cut at a word boundary.
func (t *Template) Render(vars map[string]string, maxLens map[string]int) string {
	return t.RenderEscaped(vars, maxLens, func(s string) string { return s })
}

// RenderEscaped is Render with every filled-in value passed through escape, for templates that are
// HTML: a customer's name must not become markup.
func (t *Template) RenderEscaped(vars map[string]string, maxLens map[string]int, escape func(string) string) string {
	var b strings.Builder
	for _, p := range t.parts {
		if p.name == "" {
			b.WriteString(p.text)
			continue
		}
		v := strings.TrimSpace(vars[p.name])
		if v == "" {
			v = p.def
		}
		if limit, ok := maxLens[p.name]; ok {
			v = Truncate(v, limit)
		}
		b.WriteString(escape(v))
	}
	return b.String()
}

// Truncate cuts s to at most limit characters, at a word boundary when there is one.
func Truncate(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	r := []rune(s)[:limit]
	if i := strings.LastIndexFunc(string(r), unicode.IsSpace); i > 0 {
		return strings.TrimSpace(string(r)[:i])
	}
	return string(r)
}

// SuffixAfterPlaceholder returns the variables directly followed by an apostrophe or a letter, such as
// {{ city }}'da. In Turkish such a suffix is right for some values and wrong for others.
func (t *Template) SuffixAfterPlaceholder() []string {
	var out []string
	for i, p := range t.parts {
		if p.name == "" || i+1 >= len(t.parts) || t.parts[i+1].name != "" {
			continue
		}
		next, _ := utf8.DecodeRuneInString(t.parts[i+1].text)
		if next == '\'' || next == '’' || unicode.IsLetter(next) {
			out = append(out, p.name)
		}
	}
	return out
}

// SMSLimit is the maximum SMS length, opt-out line included (DECISIONS.md, 30).
const SMSLimit = 160

// smsOptOut is the line added after every SMS: a keyword the recipient replies with. The provider
// reports the reply as an opt-out (DECISIONS.md, 3); a link would not fit the length budget.
var smsOptOut = map[string]string{
	"tr": "Çıkış: RET yaz, 3434'e gönder",
	"en": "Reply STOP to opt out",
}

// SMSOptOut returns the opt-out line for lang (English when unknown).
func SMSOptOut(lang string) string {
	if s, ok := smsOptOut[lang]; ok {
		return s
	}
	return smsOptOut["en"]
}

// SMSBudget is how many characters the SMS text itself may use in lang: the limit minus a line break
// and the opt-out line.
func SMSBudget(lang string) int {
	return SMSLimit - 1 - utf8.RuneCountInString(SMSOptOut(lang))
}
