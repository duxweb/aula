package aula

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCacheBasicTTLAndDelete(t *testing.T) {
	c := NewCache[string, int](16, 40*time.Millisecond)

	if _, ok := c.Get("missing"); ok {
		t.Fatal("expected miss for missing key")
	}

	c.Set("a", 1)
	c.Set("b", 2)
	if v, ok := c.Get("a"); !ok || v != 1 {
		t.Fatalf("expected (1, true), got (%d, %v)", v, ok)
	}
	if c.Len() != 2 {
		t.Fatalf("expected Len() == 2, got %d", c.Len())
	}

	c.Delete("a")
	if _, ok := c.Get("a"); ok {
		t.Fatal("expected miss after Delete")
	}

	c.Set("c", 3)
	c.DeleteFunc(func(k string, v int) bool { return v%2 == 0 })
	if _, ok := c.Get("b"); ok {
		t.Fatal("expected b removed by DeleteFunc")
	}
	if v, ok := c.Get("c"); !ok || v != 3 {
		t.Fatalf("expected c retained, got (%d, %v)", v, ok)
	}

	time.Sleep(55 * time.Millisecond)
	if _, ok := c.Get("c"); ok {
		t.Fatal("expected c expired")
	}
	if c.Len() != 0 {
		t.Fatalf("expected Len() == 0 after expiry, got %d", c.Len())
	}

	c.Set("d", 4)
	c.Clear()
	if c.Len() != 0 {
		t.Fatalf("expected Len() == 0 after Clear, got %d", c.Len())
	}
}

func TestCacheBoundedEviction(t *testing.T) {
	c := NewCache[int, string](3, time.Minute)
	c.Set(1, "one")
	c.Set(2, "two")
	c.Set(3, "three")
	c.Set(4, "four")

	if c.Len() != 3 {
		t.Fatalf("expected Len() == 3, got %d", c.Len())
	}
	if _, ok := c.Get(1); ok {
		t.Fatal("expected oldest entry 1 to be evicted")
	}
	for _, k := range []int{2, 3, 4} {
		if _, ok := c.Get(k); !ok {
			t.Fatalf("expected key %d to remain cached", k)
		}
	}
}

func TestCacheGetOrLoadSingleflight(t *testing.T) {
	c := NewCache[string, int](16, time.Minute)

	var calls atomic.Int32
	gate := make(chan struct{})

	const workers = 8
	var wg sync.WaitGroup
	results := make([]int, workers)
	errs := make([]error, workers)

	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			v, err := c.GetOrLoad(context.Background(), "shared", func(ctx context.Context) (int, error) {
				calls.Add(1)
				<-gate
				return 42, nil
			})
			results[idx] = v
			errs[idx] = err
		}(i)
	}

	time.Sleep(15 * time.Millisecond)
	close(gate)
	wg.Wait()

	if calls.Load() != 1 {
		t.Fatalf("expected loader called once, got %d", calls.Load())
	}
	for i := range workers {
		if errs[i] != nil || results[i] != 42 {
			t.Fatalf("worker %d got (%d, %v), want (42, nil)", i, results[i], errs[i])
		}
	}
}

func TestCacheGetOrLoadErrorNotCachedAndClearPreventsStaleWrite(t *testing.T) {
	c := NewCache[string, string](16, time.Minute)

	wantErr := errors.New("boom")
	if _, err := c.GetOrLoad(context.Background(), "err", func(ctx context.Context) (string, error) {
		return "", wantErr
	}); !errors.Is(err, wantErr) {
		t.Fatalf("expected %v, got %v", wantErr, err)
	}
	if _, ok := c.Get("err"); ok {
		t.Fatal("expected error result not cached")
	}

	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})

	go func() {
		defer close(done)
		_, _ = c.GetOrLoad(context.Background(), "k", func(ctx context.Context) (string, error) {
			close(started)
			<-release
			return "stale", nil
		})
	}()

	<-started
	c.Clear()
	close(release)
	<-done

	if _, ok := c.Get("k"); ok {
		t.Fatal("expected in-flight load before Clear not to populate cache")
	}
}

func TestCacheGetOrLoadWaiterContextCancel(t *testing.T) {
	c := NewCache[string, string](16, time.Minute)
	started := make(chan struct{})
	release := make(chan struct{})

	go func() {
		_, _ = c.GetOrLoad(context.Background(), "slow", func(ctx context.Context) (string, error) {
			close(started)
			<-release
			return "ok", nil
		})
	}()

	<-started
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Millisecond)
	defer cancel()

	if _, err := c.GetOrLoad(ctx, "slow", func(ctx context.Context) (string, error) {
		t.Fatal("waiter should not invoke loader")
		return "", nil
	}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded, got %v", err)
	}
	close(release)
}

func TestCacheEvictionAfterRefreshRemovalAndClear(t *testing.T) {
	c := NewCache[int, int](2, time.Minute)
	c.Set(1, 1)
	c.Set(2, 2)
	c.Set(1, 3)
	c.Set(3, 4)
	if _, ok := c.Get(2); ok {
		t.Fatal("refresh did not move key to the end")
	}
	c.DeleteFunc(func(k, v int) bool { return k == 1 })
	c.Set(4, 5)
	c.Set(5, 6)
	if _, ok := c.Get(3); ok {
		t.Fatal("stale node blocked eviction")
	}
	c.Clear()
	c.Set(6, 7)
	c.Set(7, 8)
	c.Set(8, 9)
	if c.Len() != 2 || c.order.Len() != 2 {
		t.Fatal("incorrect queue length")
	}
}

func TestCacheLastWaiterCancelsAndDetachesLoader(t *testing.T) {
	c := NewCache[string, int](8, 0)
	ctx, cancel := context.WithCancel(t.Context())
	started, stopped := make(chan struct{}), make(chan struct{})
	result := make(chan error, 1)
	go func() {
		_, err := c.GetOrLoad(ctx, "a", func(load context.Context) (int, error) {
			close(started)
			select {
			case <-load.Done():
				close(stopped)
			case <-time.After(3 * time.Second):
			}
			return 1, nil
		})
		result <- err
	}()
	<-started
	cancel()
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("abandoned loader is still running")
	}
	value, err := c.GetOrLoad(t.Context(), "a", func(context.Context) (int, error) { return 2, nil })
	if err != nil || value != 2 {
		t.Fatalf("stale result %d: %v", value, err)
	}
}

func TestLRUReadUpdatesEvictionOrder(t *testing.T) {
	c := NewLRUCache[string, int](2)
	c.Set("a", 1)
	c.Set("b", 2)
	c.Get("a")
	c.Set("c", 3)
	if _, ok := c.Get("b"); ok {
		t.Fatal("least recently used entry survived")
	}
	if v, ok := c.Get("a"); !ok || v != 1 {
		t.Fatal("recently read entry was evicted")
	}
}
