package team

import (
	"sync"
	"time"
)

const cacheTTL = 2 * time.Minute

type cacheEntry struct {
	access    *EffectiveAccess
	expiresAt time.Time
}

// accessCache is a simple in-memory TTL cache keyed by username.
type accessCache struct {
	mu      sync.RWMutex
	entries map[string]cacheEntry
}

func newAccessCache() *accessCache {
	c := &accessCache{entries: make(map[string]cacheEntry)}
	go c.evictLoop()
	return c
}

func (c *accessCache) get(username string) (*EffectiveAccess, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	e, ok := c.entries[username]
	if !ok || time.Now().After(e.expiresAt) {
		return nil, false
	}
	return e.access, true
}

func (c *accessCache) set(username string, access *EffectiveAccess) {
	c.mu.Lock()
	c.entries[username] = cacheEntry{access: access, expiresAt: time.Now().Add(cacheTTL)}
	c.mu.Unlock()
}

func (c *accessCache) invalidate(username string) {
	c.mu.Lock()
	delete(c.entries, username)
	c.mu.Unlock()
}

func (c *accessCache) invalidateAll() {
	c.mu.Lock()
	c.entries = make(map[string]cacheEntry)
	c.mu.Unlock()
}

func (c *accessCache) evictLoop() {
	tick := time.NewTicker(5 * time.Minute)
	for range tick.C {
		now := time.Now()
		c.mu.Lock()
		for k, e := range c.entries {
			if now.After(e.expiresAt) {
				delete(c.entries, k)
			}
		}
		c.mu.Unlock()
	}
}
