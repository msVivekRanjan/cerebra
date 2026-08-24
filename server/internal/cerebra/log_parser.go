package cerebra

import (
	"context"
	"log/slog"
	"strings"
)

// Quota signals indicate the provider refused service for billing /
// rate reasons: routing elsewhere (or waiting) helps. They are matched
// case-insensitively as substrings because providers embed them in
// longer error envelopes ("Error: 429 ... insufficient_quota").
var quotaSignals = []string{
	"insufficient_quota",
	"rate_limit_exceeded",
	"quota exceeded",
}

// Context signals mean the prompt did not fit the model's window.
// Switching models does not reliably help and the task itself is at
// fault, so these are deliberately NOT treated as unavailability even
// when the same line also mentions limits or quota-adjacent wording
// ("This model's maximum context length ... rate_limit" style envelopes
// exist in the wild). Checked before quota signals.
var contextSignals = []string{
	"context_length_exceeded",
	"context length exceeded",
	"maximum context length",
}

// ScanQuotaExhaustion reports whether any line carries a quota-style
// exhaustion signal, returning the matched signal text. Lines matching a
// context-window signal first are skipped: an out-of-context task must
// not poison the availability of its runtime's model.
func ScanQuotaExhaustion(lines []string) (signal string, exhausted bool) {
	for _, line := range lines {
		lower := strings.ToLower(line)
		if containsAny(lower, contextSignals) {
			continue
		}
		if sig := matchSignal(lower); sig != "" {
			return sig, true
		}
	}
	return "", false
}

func matchSignal(lowerLine string) string {
	for _, sig := range quotaSignals {
		if strings.Contains(lowerLine, sig) {
			return sig
		}
	}
	return ""
}

func containsAny(line string, needles []string) bool {
	for _, n := range needles {
		if strings.Contains(line, n) {
			return true
		}
	}
	return false
}

// LogScanner binds log parsing to the unavailability cache: observing a
// captured task log marks the routed pair unavailable only on genuine
// quota signals.
type LogScanner struct {
	Cache  *UnavailabilityCache
	Logger *slog.Logger
}

// Observe scans lines from a run of (runtimeID, model) and marks the
// pair unavailable with the default TTL on quota exhaustion. Returns
// true when a mark was made. A nil cache makes Observe a pure scan.
func (s LogScanner) Observe(ctx context.Context, runtimeID, model string, lines []string) bool {
	signal, exhausted := ScanQuotaExhaustion(lines)
	if !exhausted || s.Cache == nil || model == "" {
		return false
	}
	if err := s.Cache.MarkUnavailable(ctx, runtimeID, model, DefaultUnavailabilityTTL); err != nil {
		if s.Logger != nil {
			s.Logger.Warn("cerebra: failed to persist model unavailability",
				"runtime_id", runtimeID, "model", model, "signal", signal, "error", err)
		}
	}
	if s.Logger != nil {
		s.Logger.Info("cerebra: marked model unavailable after quota signal",
			"runtime_id", runtimeID, "model", model, "signal", signal)
	}
	return true
}
