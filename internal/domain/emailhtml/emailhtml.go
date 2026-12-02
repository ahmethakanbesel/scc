// Package emailhtml cleans the HTML of hand-edited email bodies against an allowed-tag list
// (FEATURES.md, F4). Only simple formatting survives: paragraphs, line breaks, bold, italic,
// underline and lists, with no attributes. Script and style contents are dropped; other tags are
// removed but their text kept. Shared by the api (cleaning edits) and the sender (rendering).
package emailhtml

import (
	"html"
	"slices"
	"strings"

	xhtml "golang.org/x/net/html"
)

var allowed = []string{"p", "br", "strong", "b", "em", "i", "u", "ul", "ol", "li"}

var dropContent = []string{"script", "style", "head", "title", "iframe", "object", "template"}

// IsHTML reports whether s looks like HTML rather than plain text.
func IsHTML(s string) bool { return strings.Contains(s, "<") && strings.Contains(s, ">") }

// Clean returns s with only allowed tags, no attributes, and text escaped.
func Clean(s string) string {
	z := xhtml.NewTokenizer(strings.NewReader(s))
	var b strings.Builder
	skip := 0
	for {
		switch z.Next() {
		case xhtml.ErrorToken:
			return strings.TrimSpace(b.String())
		case xhtml.TextToken:
			if skip == 0 {
				b.WriteString(html.EscapeString(string(z.Text())))
			}
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			name, _ := z.TagName()
			tag := string(name)
			switch {
			case slices.Contains(dropContent, tag):
				skip++
			case skip == 0 && slices.Contains(allowed, tag):
				b.WriteString("<" + tag + ">")
			}
		case xhtml.EndTagToken:
			name, _ := z.TagName()
			tag := string(name)
			switch {
			case slices.Contains(dropContent, tag):
				skip = max(skip-1, 0)
			case skip == 0 && slices.Contains(allowed, tag) && tag != "br":
				b.WriteString("</" + tag + ">")
			}
		case xhtml.CommentToken, xhtml.DoctypeToken:
		}
	}
}

// Text returns the visible text of cleaned HTML, for length checks.
func Text(s string) string {
	z := xhtml.NewTokenizer(strings.NewReader(s))
	var b strings.Builder
	for {
		switch z.Next() {
		case xhtml.ErrorToken:
			return strings.TrimSpace(b.String())
		case xhtml.TextToken:
			b.Write(z.Text())
		case xhtml.StartTagToken, xhtml.EndTagToken, xhtml.SelfClosingTagToken, xhtml.CommentToken, xhtml.DoctypeToken:
			b.WriteString(" ")
		}
	}
}
