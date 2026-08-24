package cerebra

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeStore struct {
	saved   []UnavailabilityEntry
	entries []UnavailabilityEntry
	saveErr error
	loadErr error
}

func (f *fakeStore) SaveUnavailability(_ context.Context, e UnavailabilityEntry) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	f.saved = append(f.saved, e)
	return nil
}

func (f *fakeStore) LoadUnavailability(context.Context) ([]UnavailabilityEntry, error) {
	if f.loadErr != nil {
		return nil, f.loadErr
	}
	return f.entries, nil
}

func TestIsAvailableUnknownPair(t *testing.T) {
	c := NewUnavailabilityCache()
	if !c.IsAvailable("r1", "m1") {
		t.Fatal("unknown pair should be available")
	}
}

func TestMarkUnavailableDefaultTTL(t *testing.T) {
	c := NewUnavailabilityCache()
	now := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return now }

	if err := c.MarkUnavailable(context.Background(), "r1", "m1", 0); err != nil {
		t.Fatalf("MarkUnavailable: %v", err)
	}
	if c.IsAvailable("r1", "m1") {
		t.Fatal("pair should be unavailable right after marking")
	}
	now = now.Add(DefaultUnavailabilityTTL - time.Second)
	if c.IsAvailable("r1", "m1") {
		t.Fatal("pair should still be unavailable just before TTL")
	}
	now = now.Add(time.Second)
	if !c.IsAvailable("r1", "m1") {
		t.Fatal("pair should become available after TTL")
	}
}

func TestMarkUnavailableCustomTTL(t *testing.T) {
	c := NewUnavailabilityCache()
	base := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)
	now := base
	c.now = func() time.Time { return now }

	if err := c.MarkUnavailable(context.Background(), "r1", "m1", 2*time.Hour); err != nil {
		t.Fatalf("MarkUnavailable: %v", err)
	}
	now = base.Add(time.Hour)
	if c.IsAvailable("r1", "m1") {
		t.Fatal("custom TTL should keep the pair unavailable past the default hour")
	}
	now = base.Add(2 * time.Hour)
	if !c.IsAvailable("r1", "m1") {
		t.Fatal("pair should recover after custom TTL")
	}
}

func TestStoreWriteThrough(t *testing.T) {
	store := &fakeStore{}
	c := NewUnavailabilityCache().WithStore(store)
	base := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return base }

	if err := c.MarkUnavailable(context.Background(), "r1", "m1", 0); err != nil {
		t.Fatalf("MarkUnavailable: %v", err)
	}
	if len(store.saved) != 1 {
		t.Fatalf("store got %d saves, want 1", len(store.saved))
	}
	if store.saved[0].RuntimeID != "r1" || store.saved[0].Model != "m1" {
		t.Errorf("saved entry = %+v", store.saved[0])
	}
	if want := base.Add(DefaultUnavailabilityTTL); !store.saved[0].ExpiresAt.Equal(want) {
		t.Errorf("ExpiresAt = %v, want %v", store.saved[0].ExpiresAt, want)
	}
}

func TestRestoreFromStore(t *testing.T) {
	base := time.Now()
	store := &fakeStore{entries: []UnavailabilityEntry{
		{RuntimeID: "r1", Model: "live", ExpiresAt: base.Add(time.Hour)},
		{RuntimeID: "r2", Model: "stale", ExpiresAt: base.Add(-time.Minute)},
	}}
	c := NewUnavailabilityCache().WithStore(store)
	if err := c.RestoreFromStore(context.Background()); err != nil {
		t.Fatalf("RestoreFromStore: %v", err)
	}
	if c.IsAvailable("r1", "live") {
		t.Error("restored live mark should be unavailable")
	}
	if !c.IsAvailable("r2", "stale") {
		t.Error("expired mark must not block availability after restore")
	}
}

func TestRestoreWithoutStoreNoop(t *testing.T) {
	c := NewUnavailabilityCache()
	if err := c.RestoreFromStore(context.Background()); err != nil {
		t.Fatalf("restore without store should be a noop, got %v", err)
	}
}

func TestStoreErrorReturnedAfterMemoryWrite(t *testing.T) {
	want := errors.New("db down")
	store := &fakeStore{saveErr: want}
	c := NewUnavailabilityCache().WithStore(store)
	err := c.MarkUnavailable(context.Background(), "r1", "m1", 0)
	if !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
	if c.IsAvailable("r1", "m1") {
		t.Error("memory state must be updated even when the store fails")
	}
}
