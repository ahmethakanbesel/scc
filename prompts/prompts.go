// Package prompts holds the versioned prompt templates, built into the binary. Changing a prompt
// means adding a new version directory (prompts/<id>/v<n>/); TestPromptHashes fails otherwise.
package prompts

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"strings"
)

//go:embed */v*/*.md
var files embed.FS

// Prompt is one version of a prompt template.
type Prompt struct {
	ID       string
	Version  int
	Template string
	Hash     string
}

// IDs and versions in use.
const (
	PlanExtraction    = "plan_extraction"
	ContentGeneration = "content_generation"
	PlanRevision      = "plan_revision"
	ContentRevision   = "content_revision"
)

// Load returns a prompt version.
func Load(id string, version int) (Prompt, error) {
	b, err := files.ReadFile(fmt.Sprintf("%s/v%d/system.md", id, version))
	if err != nil {
		return Prompt{}, fmt.Errorf("prompt %s v%d: %w", id, version, err)
	}
	sum := sha256.Sum256(b)
	return Prompt{ID: id, Version: version, Template: string(b), Hash: hex.EncodeToString(sum[:])}, nil
}

// Render replaces {{slot}} markers. Slots are filled once at startup with catalog text and schemas,
// so the rendered prompt stays the same between calls and can be cached.
func (p Prompt) Render(slots map[string]string) string {
	out := p.Template
	for k, v := range slots {
		out = strings.ReplaceAll(out, "{{"+k+"}}", v)
	}
	return out
}
