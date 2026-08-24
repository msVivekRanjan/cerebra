package cerebra

import (
	"context"
	"sync"
	"time"
)

// DefaultUnavailabilityTTL is how long a marked (runtime, model) pair
// stays unavailable when the caller does not specify a TTL. One hour
// matches provider quota windows that reset on an hourly basis.
const DefaultUnavailabilityTTL = time.Hour

// UnavailabilityEntry is one marked (runtime, model) pair.
type UnavailabilityEntry struct {
	RuntimeID string
	Model     string
	ExpiresAt time.Time
}

// Expired reports whether the entry's window has passed at ts.
func (e UnavailabilityEntry) Expired(ts time.Time) bool {
	return !ts.Before(e.ExpiresAt)
}

// UnavailabilityStore persists unavailability marks across daemon
// restarts and across the server processes that read them. The in-memory
// cache is always authoritative for reads; the store is write-through on
// MarkUnavailable and hydrates on RestoreFromStore.
type UnavailabilityStore interface {
	SaveUnavailability(ctx context.Context, entry UnavailabilityEntry) error
	LoadUnavailability(ctx context.Context) ([]UnavailabilityEntry, error)
}

// UnavailabilityCache tracks which (runtime, model) pairs are currently
// believed unusable due to quota exhaustion. Reads are served from
// memory only, so IsAvailable never blocks on the database; persistence
// is best-effort and failures are reported to the caller but do not
// affect the in-memory state.
type UnavailabilityCache struct {
	mu      sync.RWMutex
	entries map[string]time.Time // "runtimeID\x00model" -> expiry
	now     func() time.Time
	store   UnavailabilityStore
}

// NewUnavailabilityCache returns a memory-only cache. Attach a durable
// backend with WithStore before use where marks must survive restarts.
func NewUnavailabilityCache() *UnavailabilityCache {
	return &UnavailabilityCache{
		entries: make(map[string]time.Time),
		now:     time.Now,
	}
}

// WithStore attaches a persistence backend and returns the cache for
// chaining.
func (c *UnavailabilityCache) WithStore(store UnavailabilityStore) *UnavailabilityCache {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.store = store
	return c
}

func unavailabilityKey(runtimeID, model string) string {
	return runtimeID + "\x00" + model
}

// IsAvailable reports whether the model is currently usable on the
// runtime. An unknown pair is available; an expired mark is pruned on
// sight and reports available.
func (c *UnavailabilityCache) IsAvailable(runtimeID, model string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	expiry, ok := c.entries[unavailabilityKey(runtimeID, model)]
	if !ok {
		return true
	}
	if !c.now().Before(expiry) {
		delete(c.entries, unavailabilityKey(runtimeID, model))
		return true
	}
	return false
}

// MarkUnavailable records the pair as unavailable until now+ttl. A ttl
// of zero or less uses DefaultUnavailabilityTTL. When a store is
// attached it receives the same entry; a store error is returned after
// the in-memory state has already been updated.
func (c *UnavailabilityCache) MarkUnavailable(ctx context.Context, runtimeID, model string, ttl time.Duration) error {
	if ttl <= 0 {
		ttl = DefaultUnavailabilityTTL
	}
	entry := UnavailabilityEntry{
		RuntimeID: runtimeID,
		Model:     model,
		ExpiresAt: c.now().Add(ttl),
	}
	c.mu.Lock()
	c.entries[unavailabilityKey(runtimeID, model)] = entry.ExpiresAt
	store := c.store
	c.mu.Unlock()
	if store == nil {
		return nil
	}
	return store.SaveUnavailability(ctx, entry)
}

// RestoreFromStore loads persisted marks into memory, replacing expired
// ones. Call once at startup; later marks are written through by
// MarkUnavailable itself.
func (c *UnavailabilityCache) RestoreFromStore(ctx context.Context) error {
	c.mu.Lock()
	store := c.store
	c.mu.Unlock()
	if store == nil {
		return nil
	}
	entries, err := store.LoadUnavailability(ctx)
	if err != nil {
		return err
	}
	now := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, e := range entries {
		if e.Expired(now) {
			continue
		}
		c.entries[unavailabilityKey(e.RuntimeID, e.Model)] = e.ExpiresAt
	}
	return nil
}
