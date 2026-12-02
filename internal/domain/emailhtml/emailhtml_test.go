package emailhtml_test

import (
	"testing"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/emailhtml"
)

func TestClean(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"keeps simple formatting", `<p>Merhaba <strong>{{ first_name }}</strong></p><ul><li>bir</li></ul>`, `<p>Merhaba <strong>{{ first_name }}</strong></p><ul><li>bir</li></ul>`},
		{"drops attributes", `<p class="x" onclick="evil()">Hi</p>`, `<p>Hi</p>`},
		{"drops scripts with their content", `<p>Hi</p><script>alert(1)</script>`, `<p>Hi</p>`},
		{"keeps the text of other tags", `<a href="javascript:x">click</a><img src=x onerror=y>`, `click`},
		{"escapes text", `<p>1 < 2 & "x"</p>`, `<p>1 &lt; 2 &amp; &#34;x&#34;</p>`},
		{"line breaks", `a<br/>b`, `a<br>b`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := emailhtml.Clean(tt.in); got != tt.want {
				t.Errorf("Clean() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestText(t *testing.T) {
	if got := emailhtml.Text(`<p>Merhaba <strong>Ayşe</strong></p>`); got != "Merhaba  Ayşe" {
		t.Errorf("Text() = %q", got)
	}
}
