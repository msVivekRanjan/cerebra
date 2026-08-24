package cerebra

import (
	"strings"
	"testing"
)

func TestParseTier(t *testing.T) {
	valid := map[string]Tier{
		"simple":   TierSimple,
		"standard": TierStandard,
		"heavy":    TierHeavy,
		" HEAVY ":  TierHeavy,
	}
	for in, want := range valid {
		if got, ok := ParseTier(in); !ok || got != want {
			t.Errorf("ParseTier(%q) = (%q, %v), want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "complex", "simplest"} {
		if _, ok := ParseTier(in); ok {
			t.Errorf("ParseTier(%q) unexpectedly valid", in)
		}
	}
}

func TestScoreClassifyWordCount(t *testing.T) {
	tests := []struct {
		name string
		text string
		want Tier
	}{
		{"empty", "", TierSimple},
		{"short one-liner", "bump the version", TierSimple},
		{
			"medium description",
			"Update the README with the new setup steps and mention the environment variables that must be exported before running the server locally for the first time",
			TierStandard,
		},
		{"long text", strings.Repeat("word ", 121), TierHeavy},
	}
	for _, tt := range tests {
		if got := ScoreClassify(tt.text); got != tt.want {
			t.Errorf("%s: ScoreClassify = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestScoreClassifyKeywords(t *testing.T) {
	tests := []struct {
		name string
		text string
		want Tier
	}{
		{"no keywords", "change the color of the button", TierSimple},
		{"one keyword", "fix the login redirect loop", TierStandard},
		{"keyword buried in larger word does not hit", "redesign the logo asset", TierSimple},
		{
			"three distinct keywords escalate to heavy",
			"refactor the auth flow, migrate sessions, and update docs",
			TierHeavy,
		},
		{
			"repeated keyword counts once",
			"fix it, fix it again, fix it a third time",
			TierStandard,
		},
	}
	for _, tt := range tests {
		if got := ScoreClassify(tt.text); got != tt.want {
			t.Errorf("%s: ScoreClassify = %q, want %q", tt.name, got, tt.want)
		}
	}
}
