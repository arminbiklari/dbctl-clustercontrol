package mysql

import (
	"context"
	"strconv"
	"time"
)

// cacheEntry is a pooled NodeClient plus its last-use timestamp for idle eviction.
type cacheEntry struct {
	client   *NodeClient
	lastUsed time.Time
}

const (
	// idleEvictAfter closes pooled clients untouched for this long, so credentials
	// for removed clusters and stale pools don't linger forever.
	idleEvictAfter = 10 * time.Minute
	// evictInterval is how often the background sweeper runs.
	evictInterval = 2 * time.Minute
)

// NewCachingNodeClientFactory creates a factory that reuses live MySQL connection
// pools across requests, keyed by host:port|username. This bounds total
// connections to each managed node by the configured per-pool limits (instead of
// one pool per in-flight request) and removes the per-request TCP+auth handshake.
//
// Use this only with static credentials (the "store" backend). Vault dynamic
// credentials rotate per request, so a username-keyed cache would thrash or serve
// revoked passwords — use the plain NewNodeClientFactory there.
func NewCachingNodeClientFactory(opts ClientOptions) *NodeClientFactory {
	f := &NodeClientFactory{
		opts:   opts,
		cache:  make(map[string]*cacheEntry),
		cached: true,
		stop:   make(chan struct{}),
	}
	go f.evictLoop()
	return f
}

// cacheKey identifies a pooled client. Host:port is unique per physical node, so
// adding the username yields a unique key per (node, credential) for static creds.
func cacheKey(addr NodeAddr, username string) string {
	return addr.Host + ":" + strconv.Itoa(addr.Port) + "|" + username
}

// connectCached returns a healthy pooled client, building one on a miss or when
// the cached pool fails its health check.
func (f *NodeClientFactory) connectCached(
	ctx context.Context,
	addr NodeAddr,
	username string,
	password []byte,
) (*NodeClient, error) {
	key := cacheKey(addr, username)

	f.mu.Lock()
	entry, ok := f.cache[key]
	f.mu.Unlock()

	if ok {
		// Fast health check; on success reuse, on failure rebuild below.
		pingCtx, cancel := context.WithTimeout(ctx, f.opts.ConnectTimeout)
		err := entry.client.db.PingContext(pingCtx)
		cancel()
		if err == nil {
			f.mu.Lock()
			entry.lastUsed = time.Now()
			f.mu.Unlock()
			return entry.client, nil
		}
		// Stale/broken pool — drop it and fall through to rebuild.
		f.mu.Lock()
		if cur, still := f.cache[key]; still && cur == entry {
			delete(f.cache, key)
		}
		f.mu.Unlock()
		entry.client.db.Close()
	}

	client, err := f.dial(ctx, addr, username, password)
	if err != nil {
		return nil, err
	}
	client.cached = true

	f.mu.Lock()
	// Another goroutine may have built the same pool concurrently; if so, keep the
	// existing one and discard ours to avoid leaking a pool.
	if existing, raced := f.cache[key]; raced {
		f.mu.Unlock()
		client.db.Close()
		f.mu.Lock()
		existing.lastUsed = time.Now()
		f.mu.Unlock()
		return existing.client, nil
	}
	f.cache[key] = &cacheEntry{client: client, lastUsed: time.Now()}
	f.mu.Unlock()
	return client, nil
}

// evictLoop periodically closes pooled clients that have been idle too long.
func (f *NodeClientFactory) evictLoop() {
	ticker := time.NewTicker(evictInterval)
	defer ticker.Stop()
	for {
		select {
		case <-f.stop:
			return
		case <-ticker.C:
			cutoff := time.Now().Add(-idleEvictAfter)
			f.mu.Lock()
			for key, entry := range f.cache {
				if entry.lastUsed.Before(cutoff) {
					delete(f.cache, key)
					entry.client.db.Close()
				}
			}
			f.mu.Unlock()
		}
	}
}

// Close stops the eviction loop and closes every pooled connection. Safe to call
// once; intended for daemon shutdown. No-op on a non-caching factory.
func (f *NodeClientFactory) Close() {
	if !f.cached {
		return
	}
	select {
	case <-f.stop:
		// already closed
	default:
		close(f.stop)
	}
	f.mu.Lock()
	for key, entry := range f.cache {
		delete(f.cache, key)
		entry.client.db.Close()
	}
	f.mu.Unlock()
}

