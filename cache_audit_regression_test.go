package aula

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestCacheSetInvalidatesInFlightLoad(t *testing.T) {
	c := NewCache[string, string](16, time.Minute)
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})

	go func() {
		defer close(done)
		_, _ = c.GetOrLoad(context.Background(), "k", func(context.Context) (string, error) {
			close(started)
			<-release
			return "stale", nil
		})
	}()

	<-started
	c.Set("k", "fresh")
	close(release)
	<-done

	got, ok := c.Get("k")
	if !ok || got != "fresh" {
		t.Fatalf("Get(k) = (%q, %v), want (%q, true)", got, ok, "fresh")
	}
}

func TestCacheDeleteFuncPreventsStaleInFlightOverwrite(t *testing.T) {
	c := NewCache[string, string](16, time.Minute)
	c.Set("other", "v")

	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})

	go func() {
		defer close(done)
		_, _ = c.GetOrLoad(context.Background(), "k", func(context.Context) (string, error) {
			close(started)
			<-release
			return "stale", nil
		})
	}()

	<-started
	c.DeleteFunc(func(k string, _ string) bool { return k == "other" })
	close(release)
	<-done

	if got, ok := c.Get("k"); ok {
		t.Fatalf("expected stale in-flight load to be discarded after DeleteFunc, got %q", got)
	}
}

func TestCacheGetOrLoadCallerCancelDoesNotPoisonWaiters(t *testing.T) {
	c := NewCache[string, string](16, time.Minute)
	started := make(chan struct{})
	release := make(chan struct{})

	leaderCtx, cancelLeader := context.WithCancel(context.Background())
	defer cancelLeader()

	leaderErr := make(chan error, 1)
	go func() {
		_, err := c.GetOrLoad(leaderCtx, "k", func(ctx context.Context) (string, error) {
			close(started)
			<-release
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			return "ok", nil
		})
		leaderErr <- err
	}()

	<-started

	waiterRes := make(chan string, 1)
	waiterErr := make(chan error, 1)
	go func() {
		v, err := c.GetOrLoad(context.Background(), "k", func(context.Context) (string, error) {
			return "unexpected", nil
		})
		waiterRes <- v
		waiterErr <- err
	}()

	// Give waiter a moment to attach to inflight call, then cancel leader.
	time.Sleep(15 * time.Millisecond)
	cancelLeader()

	select {
	case err := <-leaderErr:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("leader err = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatalf("leader did not return promptly on cancel")
	}

	close(release)

	select {
	case err := <-waiterErr:
		if err != nil {
			t.Fatalf("waiter err = %v, want nil", err)
		}
		if got := <-waiterRes; got != "ok" {
			t.Fatalf("waiter val = %q, want %q", got, "ok")
		}
	case <-time.After(time.Second):
		t.Fatalf("waiter did not receive result")
	}
}
