package ingestkey_test

import (
	"testing"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/ingestkey"
)

func TestNewParseMatch(t *testing.T) {
	id, key, hash := ingestkey.New()
	gotID, secret, err := ingestkey.Parse(key)
	if err != nil || gotID != id || !ingestkey.Matches(secret, hash) || ingestkey.Matches(secret+"x", hash) {
		t.Fatalf("Parse(%q) = %q, %q, %v", key, gotID, secret, err)
	}
	devID, devKey := ingestkey.Dev("s", "acme-moda")
	if pid, _, err := ingestkey.Parse(devKey); err != nil || pid != devID {
		t.Errorf("dev key %q doesn't parse: %v", devKey, err)
	}
}

func TestParseRejects(t *testing.T) {
	for _, k := range []string{"", "scc_ik_", "scc_ik_short_x", "dev-internal-token", "scc_ik_abcdefghijkl"} {
		if _, _, err := ingestkey.Parse(k); err == nil {
			t.Errorf("Parse(%q) accepted", k)
		}
	}
}
