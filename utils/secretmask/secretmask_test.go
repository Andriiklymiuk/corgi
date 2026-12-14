package secretmask

import (
	"strings"
	"testing"
)

func TestKeysMasksKnownKeyShapes(t *testing.T) {
	secrets := []string{
		"sk-ant-api03-" + strings.Repeat("a1B2", 8),
		"sk-proj-" + strings.Repeat("Zx9", 10),
		"ghp_" + strings.Repeat("a1B2c3", 6),
		"github_pat_" + strings.Repeat("a1B2_c3", 6),
		"glpat-" + strings.Repeat("a1B2", 5),
		"xoxb-1234567890-abcdefghij",
		"AIza" + strings.Repeat("a1B2c", 7),
		"AKIAIOSFODNN7EXAMPLE",
		"lin_api_" + strings.Repeat("a1B2", 6),
		"123456789:AA" + strings.Repeat("a1B", 11),
		"eyJhbGciOiJI.eyJzdWIiOiIx.c2lnbmF0dXJl",
	}
	for _, secret := range secrets {
		got := Keys("the run failed: key " + secret + " was refused")
		if strings.Contains(got, secret) || !strings.Contains(got, Mask) {
			t.Errorf("%q was not masked: %q", secret, got)
		}
	}
	if got := Keys("clone of https://bot:hunter22@git.example.com/a.git failed"); strings.Contains(got, "hunter22") {
		t.Errorf("url credentials kept: %q", got)
	}
}

func TestKeysLeavesOrdinaryTextAlone(t *testing.T) {
	for _, plain := range []string{
		"context tokens: 152000 of 200000",
		"api needs you: Bash git push",
		"PR acme/api#12: checks failed (exit 1)",
		"https://github.com/acme/api/pull/12",
		"task-risk-score is 7",
	} {
		if got := Keys(plain); got != plain {
			t.Errorf("%q became %q", plain, got)
		}
	}
}
