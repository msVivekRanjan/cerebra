package cerebra

import "testing"

func TestResolveAffinity(t *testing.T) {
	tests := []struct {
		name        string
		tier        Tier
		storedModel string
		want        AffinityResult
	}{
		{"no stored model", TierSimple, "", AffinityNone},
		{"no stored model, heavy tier", TierHeavy, "", AffinityNone},
		{"stored, simple task keeps", TierSimple, "m-1", AffinityKept},
		{"stored, standard task keeps", TierStandard, "m-1", AffinityKept},
		{"stored, heavy escalates", TierHeavy, "m-1", AffinityEscalated},
	}
	for _, tt := range tests {
		if got := ResolveAffinity(tt.tier, tt.storedModel); got != tt.want {
			t.Errorf("%s: ResolveAffinity(%q, %q) = %d, want %d", tt.name, tt.tier, tt.storedModel, got, tt.want)
		}
	}
}

func TestSessionKindConstants(t *testing.T) {
	if SessionKindIssue != "issue" || SessionKindChat != "chat" {
		t.Errorf("session kind values drifted: %q %q", SessionKindIssue, SessionKindChat)
	}
}
