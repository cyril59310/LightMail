package api

import (
	"testing"
	"time"
)

func TestRateLimiter(t *testing.T) {
	cur := time.Unix(1_700_000_000, 0)
	l := newRateLimiter(3, 10*time.Second)
	l.now = func() time.Time { return cur }
	for i := range 3 {
		if ok, _ := l.allow(1); !ok {
			t.Fatalf("request %d refused within the burst", i+1)
		}
	}
	ok, wait := l.allow(1)
	if ok || wait <= 0 || wait > 10*time.Second {
		t.Fatalf("over the burst: %v %v", ok, wait)
	}
	if ok, _ := l.allow(2); !ok {
		t.Fatal("budgets must be per user")
	}
	cur = cur.Add(10 * time.Second)
	if ok, _ := l.allow(1); !ok {
		t.Fatal("a token must come back after the interval")
	}
	if ok, _ := l.allow(1); ok {
		t.Fatal("only one token after one interval")
	}
	cur = cur.Add(time.Hour)
	l.gcLocked(cur)
	if len(l.buckets) != 0 {
		t.Fatalf("full buckets kept: %d", len(l.buckets))
	}
}
