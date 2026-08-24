package cerebra

import (
	"context"
	"testing"
	"time"
)

func TestModelForFallbackToStandard(t *testing.T) {
	m := TierModelMap{"standard": "std-model"}
	if got := m.ModelFor(TierSimple); got != "std-model" {
		t.Errorf("simple fallback = %q, want std-model", got)
	}
	if got := m.ModelFor(TierHeavy); got != "std-model" {
		t.Errorf("heavy fallback = %q, want std-model", got)
	}
	if got := m.ModelFor(TierStandard); got != "std-model" {
		t.Errorf("standard = %q, want std-model", got)
	}
	if got := (TierModelMap{}).ModelFor(TierHeavy); got != "" {
		t.Errorf("empty map should return empty model, got %q", got)
	}
}

func TestSelectPrimaryAvailable(t *testing.T) {
	r := NewRouter(nil)
	runtimeID, model := r.Select(
		RuntimeTierModelMap{RuntimeID: "r1", TierModelMap: TierModelMap{"standard": "m-std"}},
		nil,
		TierStandard,
	)
	if runtimeID != "r1" || model != "m-std" {
		t.Errorf("Select = (%q, %q), want (r1, m-std)", runtimeID, model)
	}
}

func TestSelectCrossRuntimeFallback(t *testing.T) {
	cache := NewUnavailabilityCache()
	base := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)
	cache.now = func() time.Time { return base }
	ctx := context.Background()
	if err := cache.MarkUnavailable(ctx, "r1", "m-std", time.Minute); err != nil {
		t.Fatalf("MarkUnavailable: %v", err)
	}
	r := NewRouter(cache)

	runtimeID, model := r.Select(
		RuntimeTierModelMap{RuntimeID: "r1", TierModelMap: TierModelMap{"standard": "m-std"}},
		[]RuntimeTierModelMap{
			{RuntimeID: "r2", TierModelMap: TierModelMap{"standard": "other-model"}},
			{RuntimeID: "r3", TierModelMap: TierModelMap{"standard": "m-std"}},
		},
		TierStandard,
	)
	if runtimeID != "r3" || model != "m-std" {
		t.Errorf("Select = (%q, %q), want (r3, m-std): must skip runtimes not carrying the same model", runtimeID, model)
	}
}

func TestSelectNoCandidateAvailable(t *testing.T) {
	cache := NewUnavailabilityCache()
	ctx := context.Background()
	for _, rt := range []string{"r1", "r2"} {
		if err := cache.MarkUnavailable(ctx, rt, "m-std", time.Minute); err != nil {
			t.Fatalf("MarkUnavailable: %v", err)
		}
	}
	runtimeID, model := NewRouter(cache).Select(
		RuntimeTierModelMap{RuntimeID: "r1", TierModelMap: TierModelMap{"standard": "m-std"}},
		[]RuntimeTierModelMap{{RuntimeID: "r2", TierModelMap: TierModelMap{"standard": "m-std"}}},
		TierStandard,
	)
	if runtimeID != "" || model != "" {
		t.Errorf("Select = (%q, %q), want empty pair when nothing is available", runtimeID, model)
	}
}

func TestSelectEmptyMapReturnsEmpty(t *testing.T) {
	runtimeID, model := NewRouter(nil).Select(RuntimeTierModelMap{RuntimeID: "r1"}, nil, TierSimple)
	if runtimeID != "" || model != "" {
		t.Errorf("Select = (%q, %q), want empty for unmapped tier", runtimeID, model)
	}
}

func TestSelectIgnoresPrimaryDuplicateInOthers(t *testing.T) {
	cache := NewUnavailabilityCache()
	if err := cache.MarkUnavailable(context.Background(), "r1", "m-std", time.Minute); err != nil {
		t.Fatalf("MarkUnavailable: %v", err)
	}
	runtimeID, _ := NewRouter(cache).Select(
		RuntimeTierModelMap{RuntimeID: "r1", TierModelMap: TierModelMap{"standard": "m-std"}},
		[]RuntimeTierModelMap{{RuntimeID: "r1", TierModelMap: TierModelMap{"standard": "m-std"}}},
		TierStandard,
	)
	if runtimeID != "" {
		t.Errorf("primary repeated in others must not be re-selected as its own fallback, got %q", runtimeID)
	}
}
