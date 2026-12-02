package composer

import (
	"fmt"
	"sort"
	"strings"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/composer"
)

// retryMessage asks the model to fix its previous reply.
func retryMessage(problems []composer.Problem) string {
	sorted := append([]composer.Problem(nil), problems...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
	var b strings.Builder
	b.WriteString("Your previous answer did not pass the checks. Fix these problems and answer again with the complete JSON object only:\n")
	for _, p := range sorted {
		path := p.Path
		if path == "" {
			path = "/"
		}
		fmt.Fprintf(&b, "- %s: %s\n", path, p.Message)
	}
	return b.String()
}
