// Package cerebra implements intelligent model routing: heuristic task
// complexity scoring, tier-to-model mapping per runtime, session affinity,
// and model unavailability tracking driven by runtime log signals.
package cerebra

import (
	"strings"
)

// Tier classifies a task's estimated complexity.
type Tier string

const (
	TierSimple   Tier = "simple"
	TierStandard Tier = "standard"
	TierHeavy    Tier = "heavy"
)

// ParseTier validates s as one of the three known tier names.
func ParseTier(s string) (Tier, bool) {
	switch Tier(strings.ToLower(strings.TrimSpace(s))) {
	case TierSimple:
		return TierSimple, true
	case TierStandard:
		return TierStandard, true
	case TierHeavy:
		return TierHeavy, true
	default:
		return "", false
	}
}

// Scoring thresholds. They are deliberately conservative: misrouting a
// small task to a stronger model costs quota, but routing a large task
// to a weak model costs a failed run.
const (
	simpleMaxWords   = 25
	standardMaxWords = 120

	keywordHitsForStandard = 1
	keywordHitsForHeavy    = 3
)

// complexityKeywords are task verbs/nouns that indicate multi-step work.
// Matched case-insensitively on word boundaries.
var complexityKeywords = []string{
	"refactor",
	"architect",
	"design",
	"migrate",
	"debug",
	"test",
	"fix",
	"add",
	"update",
}

// ScoreClassify estimates the complexity tier of a task description
// (title plus body, already concatenated by the caller).
//
// Heuristic: word count dominates, keyword hits amplify. A short text
// with several keywords still lands in standard — keywords alone are a
// weak signal, since issue templates are full of words like "add" and
// "fix".
func ScoreClassify(text string) Tier {
	words := len(strings.Fields(text))
	hits := countKeywordHits(text)

	switch {
	case words > standardMaxWords || hits >= keywordHitsForHeavy:
		return TierHeavy
	case words > simpleMaxWords || hits >= keywordHitsForStandard:
		return TierStandard
	default:
		return TierSimple
	}
}

func countKeywordHits(text string) int {
	lower := strings.ToLower(text)
	hits := 0
	for _, kw := range complexityKeywords {
		if containsWord(lower, kw) {
			hits++
		}
	}
	return hits
}

// containsWord reports whether s contains needle delimited by
// non-alphanumeric boundaries, so "redesign" does not hit "design".
func containsWord(s, needle string) bool {
	for i := 0; i+len(needle) <= len(s); i++ {
		if s[i:i+len(needle)] != needle {
			continue
		}
		before := i == 0 || !isAlnum(s[i-1])
		after := i+len(needle) == len(s) || !isAlnum(s[i+len(needle)])
		if before && after {
			return true
		}
	}
	return false
}

func isAlnum(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}
