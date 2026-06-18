package cache

import (
	"testing"
	"time"
)

func TestTTLHitMissExpire(t *testing.T) {
	t.Parallel()
	c := NewTTL[int](50 * time.Millisecond)

	if _, ok := c.Get("a"); ok {
		t.Fatal("empty cache must miss")
	}

	c.Set("a", 42)
	if v, ok := c.Get("a"); !ok || v != 42 {
		t.Fatalf("hit: got (%d,%v), want (42,true)", v, ok)
	}

	time.Sleep(70 * time.Millisecond)
	if _, ok := c.Get("a"); ok {
		t.Fatal("entry must expire after ttl")
	}
}

func TestTTLOverwrite(t *testing.T) {
	t.Parallel()
	c := NewTTL[string](time.Hour)
	c.Set("k", "old")
	c.Set("k", "new")
	if v, _ := c.Get("k"); v != "new" {
		t.Fatalf("got %q, want new", v)
	}
}
