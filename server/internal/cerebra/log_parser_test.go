package cerebra

import (
	"context"
	"testing"
	"time"
)

func TestScanQuotaExhaustion(t *testing.T) {
	tests := []struct {
		name      string
		lines     []string
		wantFound bool
		wantSig   string
	}{
		{"no output", nil, false, ""},
		{
			"insufficient_quota",
			[]string{"2026-08-24 openclaw: Error 429: You exceeded your current quota, insufficient_quota"},
			true,
			"insufficient_quota",
		},
		{
			"rate_limit_exceeded",
			[]string{"error: rate_limit_exceeded for org"},
			true,
			"rate_limit_exceeded",
		},
		{
			"quota exceeded prose form, case-insensitive",
			[]string{"API error: Quota Exceeded for this project"},
			true,
			"quota exceeded",
		},
		{
			"signal buried mid-log",
			[]string{"retrying", "attempt 2 failed: insufficient_quota, giving up"},
			true,
			"insufficient_quota",
		},
		{
			"context_length_exceeded alone is not quota",
			[]string{"prompt is too long: context_length_exceeded"},
			false,
			"",
		},
		{
			"context signal shields a quota-looking line on the same log line",
			[]string{"context length exceeded while retrying after rate_limit_exceeded"},
			false,
			"",
		},
		{
			"context line skipped, quota line elsewhere still fires",
			[]string{
				"turn 3: context_length_exceeded",
				"turn 4: insufficient_quota",
			},
			true,
			"insufficient_quota",
		},
	}
	for _, tt := range tests {
		sig, found := ScanQuotaExhaustion(tt.lines)
		if found != tt.wantFound || sig != tt.wantSig {
			t.Errorf("%s: ScanQuotaExhaustion = (%q, %v), want (%q, %v)", tt.name, sig, found, tt.wantSig, tt.wantFound)
		}
	}
}

func TestLogScannerObserveMarksOnlyOnQuota(t *testing.T) {
	cache := NewUnavailabilityCache()
	scanner := LogScanner{Cache: cache}

	if scanner.Observe(context.Background(), "r1", "m1", []string{"context_length_exceeded"}) {
		t.Error("context exhaustion must not mark unavailable")
	}
	if !cache.IsAvailable("r1", "m1") {
		t.Fatal("model should remain available")
	}
	if !scanner.Observe(context.Background(), "r1", "m1", []string{"Error: insufficient_quota"}) {
		t.Error("quota exhaustion should mark unavailable")
	}
	if cache.IsAvailable("r1", "m1") {
		t.Error("pair should be unavailable after quota mark")
	}
}

func TestLogScannerNilCachePureScan(t *testing.T) {
	scanner := LogScanner{}
	if scanner.Observe(context.Background(), "r1", "m1", []string{"rate_limit_exceeded"}) {
		t.Error("nil cache must not report a mark")
	}
	if _, found := ScanQuotaExhaustion([]string{"rate_limit_exceeded"}); !found {
		t.Error("scan should still detect the signal")
	}
}

func TestLogScannerEmptyModelNoMark(t *testing.T) {
	cache := NewUnavailabilityCache()
	scanner := LogScanner{Cache: cache}
	if scanner.Observe(context.Background(), "r1", "", []string{"insufficient_quota"}) {
		t.Error("empty model must not be marked")
	}
	if !cache.IsAvailable("r1", "") {
		t.Error("empty-model pair must stay available")
	}
}

func TestLogScannerMarkUsesDefaultTTL(t *testing.T) {
	cache := NewUnavailabilityCache()
	base := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)
	cache.now = func() time.Time { return base }
	scanner := LogScanner{Cache: cache}

	scanner.Observe(context.Background(), "r1", "m1", []string{"insufficient_quota"})
	cache.now = func() time.Time { return base.Add(DefaultUnavailabilityTTL - time.Second) }
	if cache.IsAvailable("r1", "m1") {
		t.Error("mark should last the default TTL")
	}
}
