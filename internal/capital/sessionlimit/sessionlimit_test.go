package sessionlimit

import (
	"sort"
	"sync"
	"testing"
	"time"
)

func TestForAPIKeySharesOneMachineWideLimiter(t *testing.T) {
	a, err := ForAPIKey("key-a", "https://demo-a.example")
	if err != nil {
		t.Fatal(err)
	}
	b, err := ForAPIKey("key-b", "https://demo-b.example")
	if err != nil {
		t.Fatal(err)
	}
	if a.path != b.path {
		t.Fatalf("limiter paths differ: %q vs %q", a.path, b.path)
	}
}

func TestLimiterSerializesConcurrentCallers(t *testing.T) {
	limiter := New(t.TempDir()+"/session.lock", 40*time.Millisecond)
	const callers = 4
	start := make(chan struct{})
	times := make([]time.Time, callers)
	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			if err := limiter.Wait(); err != nil {
				t.Errorf("Wait() error: %v", err)
				return
			}
			times[i] = time.Now()
		}(i)
	}
	close(start)
	wg.Wait()
	sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })
	for i := 1; i < len(times); i++ {
		if gap := times[i].Sub(times[i-1]); gap < 30*time.Millisecond {
			t.Fatalf("concurrent requests were only %s apart; want at least 30ms", gap)
		}
	}
}
