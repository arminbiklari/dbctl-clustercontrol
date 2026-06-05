package mysql

import "testing"

func TestCacheKeyUniquePerNodeAndUser(t *testing.T) {
	a := NodeAddr{Host: "10.0.0.1", Port: 3306}
	b := NodeAddr{Host: "10.0.0.2", Port: 3306}

	if got := cacheKey(a, "repl"); got != "10.0.0.1:3306|repl" {
		t.Fatalf("unexpected key: %q", got)
	}
	// Different host → different key.
	if cacheKey(a, "repl") == cacheKey(b, "repl") {
		t.Fatal("keys collide across hosts")
	}
	// Different user (e.g. replication vs management creds) → different key.
	if cacheKey(a, "repl") == cacheKey(a, "dba_admin") {
		t.Fatal("keys collide across usernames")
	}
	// Same node+user → stable key (reuse).
	if cacheKey(a, "repl") != cacheKey(a, "repl") {
		t.Fatal("key not stable")
	}
}

func TestCachedClientCloseIsNoOp(t *testing.T) {
	// A cached client must not touch its pool on Close so callers can keep their
	// `defer client.Close()` while the factory owns the pool lifetime. db is nil
	// here; a non-no-op Close would panic.
	c := &NodeClient{cached: true}
	if err := c.Close(); err != nil {
		t.Fatalf("cached Close should be no-op, got %v", err)
	}
}

func TestCachingFactoryClose(t *testing.T) {
	// Close on a caching factory with an empty cache must stop the evict loop
	// cleanly and be safe to call.
	f := NewCachingNodeClientFactory(DefaultClientOptions())
	f.Close()
	// Second close must not panic (idempotent stop channel).
	f.Close()
}
