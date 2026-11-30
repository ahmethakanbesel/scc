package prompts_test

import (
	"encoding/json"
	"os"
	"strconv"
	"testing"

	"github.com/ahmethakanbesel/smart-campaign-composer/prompts"
)

// A released prompt version must never change: its hash is recorded in hashes.json. Edit a prompt by
// adding a new version directory and recording its hash.
func TestPromptHashes(t *testing.T) {
	raw, err := os.ReadFile("hashes.json")
	if err != nil {
		t.Fatal(err)
	}
	var recorded map[string]map[string]string
	if err := json.Unmarshal(raw, &recorded); err != nil {
		t.Fatal(err)
	}
	for id, versions := range recorded {
		for v, want := range versions {
			n, err := strconv.Atoi(v)
			if err != nil {
				t.Fatal(err)
			}
			p, err := prompts.Load(id, n)
			if err != nil {
				t.Fatal(err)
			}
			if p.Hash != want {
				t.Errorf("%s v%d changed (hash %s, recorded %s): add a new version instead", id, n, p.Hash, want)
			}
		}
	}
}
