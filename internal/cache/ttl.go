// Package cache provides a tiny concurrency-safe time-to-live cache used to
// amortize short-lived repeated reads (QAN aggregations, 30-day snapshot scans)
// so the analyzer and HTTP server do not re-run the same expensive query on every
// 5-minute cycle or every dashboard refresh. It is a read accelerator, not a
// correctness-critical store: a miss simply triggers a fresh load.
package cache

import (
	"sync"
	"time"
)

// TTL is a string-keyed cache whose entries expire after a fixed duration.
type TTL[V any] struct {
	ttl  time.Duration
	mu   sync.Mutex
	data map[string]entry[V]
}

type entry[V any] struct {
	val     V
	expires time.Time
}

// NewTTL returns a cache whose entries live for ttl.
func NewTTL[V any](ttl time.Duration) *TTL[V] {
	return &TTL[V]{ttl: ttl, data: make(map[string]entry[V])}
}

// Get returns the cached value when present and not expired.
func (c *TTL[V]) Get(key string) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.data[key]
	if !ok || time.Now().After(e.expires) {
		if ok {
			delete(c.data, key) // drop the expired entry so the map cannot grow unbounded
		}
		var zero V
		return zero, false
	}
	return e.val, true
}

// Set stores val under key with the cache's TTL.
func (c *TTL[V]) Set(key string, val V) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.data[key] = entry[V]{val: val, expires: time.Now().Add(c.ttl)}
}
