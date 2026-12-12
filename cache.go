package aula

import (
	"container/list"
	"context"
	"errors"
	"sync"
	"time"
)

type cacheEntry[V any] struct {
	val       V
	expiresAt time.Time
	position  *list.Element
}

type cacheCall[V any] struct {
	done        chan struct{}
	val         V
	err         error
	invalidated bool
	waiters     int
	cancel      context.CancelFunc
}

// Cache is a concurrency-safe generic in-memory TTL cache with bounded size
// and per-key singleflight deduplication.
type Cache[K comparable, V any] struct {
	mu         sync.RWMutex
	maxEntries int
	lru        bool
	ttl        time.Duration
	gen        uint64
	order      list.List
	items      map[K]cacheEntry[V]
	inflight   map[K]*cacheCall[V]
}

// NewCache creates a bounded TTL cache.
// A non-positive maxEntries disables the entry count cap.
// A non-positive ttl disables time-based expiration.
func NewCache[K comparable, V any](maxEntries int, ttl time.Duration) *Cache[K, V] {
	return &Cache[K, V]{
		maxEntries: maxEntries,
		ttl:        ttl,
		items:      make(map[K]cacheEntry[V]),
		inflight:   make(map[K]*cacheCall[V]),
	}
}

// NewLRUCache creates a cache without TTL that evicts the least recently
// accessed entry. As with NewCache, non-positive capacity disables eviction.
func NewLRUCache[K comparable, V any](maxEntries int) *Cache[K, V] {
	c := NewCache[K, V](maxEntries, 0)
	c.lru = maxEntries > 0
	return c
}

func (c *Cache[K, V]) expired(entry cacheEntry[V], now time.Time) bool {
	return c.ttl > 0 && !now.Before(entry.expiresAt)
}

// Get returns the cached value for key if present and unexpired.
func (c *Cache[K, V]) Get(key K) (V, bool) {
	var zero V
	if c == nil {
		return zero, false
	}
	if c.lru {
		c.mu.Lock()
		entry, ok := c.items[key]
		if ok {
			c.order.MoveToBack(entry.position)
		}
		c.mu.Unlock()
		return entry.val, ok
	}
	now := time.Now()
	c.mu.RLock()
	entry, ok := c.items[key]
	c.mu.RUnlock()
	if !ok || c.expired(entry, now) {
		return zero, false
	}
	return entry.val, true
}

// Set stores val under key, evicting expired or oldest entries if needed to stay within maxEntries.
func (c *Cache[K, V]) Set(key K, val V) {
	if c == nil {
		return
	}
	c.mu.Lock()
	if call, ok := c.inflight[key]; ok {
		call.invalidated = true
		delete(c.inflight, key)
	}
	c.setLocked(key, val, time.Now())
	c.mu.Unlock()
}

func (c *Cache[K, V]) setLocked(key K, val V, now time.Time) {
	if c.items == nil {
		c.items = make(map[K]cacheEntry[V])
	}
	// All entries share a TTL, so insertion order also orders expiration.
	// Refresh moves a key to the tail without retaining stale queue nodes.
	entry, exists := c.items[key]
	if c.maxEntries > 0 {
		if exists {
			c.order.MoveToBack(entry.position)
		} else {
			if len(c.items) >= c.maxEntries {
				c.removeLocked(*c.order.Front().Value.(*K))
			}
			entry.position = c.order.PushBack(&key)
		}
	}
	entry.val = val
	if c.ttl > 0 {
		entry.expiresAt = now.Add(c.ttl)
	}
	c.items[key] = entry
}

func (c *Cache[K, V]) removeLocked(key K) {
	if pos := c.items[key].position; pos != nil {
		c.order.Remove(pos)
	}
	delete(c.items, key)
}

// GetOrLoad returns the cached value for key or invokes loader once across concurrent callers
// for the same key (singleflight). Errors from loader are not cached.
func (c *Cache[K, V]) GetOrLoad(ctx context.Context, key K, loader func(context.Context) (V, error)) (V, error) {
	var zero V
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return zero, err
		}
	}
	if c == nil {
		return loader(ctx)
	}

	if val, ok := c.Get(key); ok {
		return val, nil
	}

	now := time.Now()
	c.mu.Lock()
	if entry, ok := c.items[key]; ok && !c.expired(entry, now) {
		if c.lru {
			c.order.MoveToBack(entry.position)
		}
		val := entry.val
		c.mu.Unlock()
		return val, nil
	}
	if c.inflight == nil {
		c.inflight = make(map[K]*cacheCall[V])
	}
	if call, ok := c.inflight[key]; ok {
		call.waiters++
		c.mu.Unlock()
		return c.waitForLoad(ctx, key, call)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	loadCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	call := &cacheCall[V]{done: make(chan struct{}), waiters: 1, cancel: cancel}
	startGen := c.gen
	c.inflight[key] = call
	c.mu.Unlock()

	go func() {
		defer cancel()
		finished := false
		defer func() {
			r := recover()
			if r != nil || !finished {
				c.mu.Lock()
				if c.inflight[key] == call {
					delete(c.inflight, key)
				}
				c.mu.Unlock()
				call.err = errors.New("cache loader panicked")
				close(call.done)
			}
		}()

		val, err := loader(loadCtx)
		call.val = val
		call.err = err

		c.mu.Lock()
		if c.inflight[key] == call {
			delete(c.inflight, key)
		}
		if err == nil && c.gen == startGen && !call.invalidated {
			c.setLocked(key, val, time.Now())
		}
		c.mu.Unlock()

		finished = true
		close(call.done)
	}()

	return c.waitForLoad(ctx, key, call)
}

// A shared load survives individual cancellations, but the last departing
// waiter cancels it and prevents an obsolete result replacing a later load.
func (c *Cache[K, V]) waitForLoad(ctx context.Context, key K, call *cacheCall[V]) (V, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case <-call.done:
		return call.val, call.err
	case <-ctx.Done():
		c.mu.Lock()
		call.waiters--
		last := call.waiters == 0
		if last {
			call.invalidated = true
			if c.inflight[key] == call {
				delete(c.inflight, key)
			}
		}
		c.mu.Unlock()
		if last {
			call.cancel()
		}
		var zero V
		return zero, ctx.Err()
	}
}

// Delete removes key from the cache and detaches any in-flight load for key.
func (c *Cache[K, V]) Delete(key K) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.removeLocked(key)
	if call, ok := c.inflight[key]; ok {
		call.invalidated = true
		delete(c.inflight, key)
	}
	c.mu.Unlock()
}

// DeleteFunc removes every entry for which fn returns true.
func (c *Cache[K, V]) DeleteFunc(fn func(K, V) bool) {
	if c == nil || fn == nil {
		return
	}
	now := time.Now()
	c.mu.Lock()
	c.gen++
	for k, v := range c.items {
		if c.expired(v, now) || fn(k, v.val) {
			c.removeLocked(k)
		}
	}
	c.mu.Unlock()
}

// Clear removes all entries and prevents in-flight loads started before Clear from populating the cache.
func (c *Cache[K, V]) Clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.gen++
	clear(c.items)
	c.order.Init()
	for k, call := range c.inflight {
		call.invalidated = true
		delete(c.inflight, k)
	}
	c.mu.Unlock()
}

// Len returns the number of unexpired entries currently stored in the cache.
func (c *Cache[K, V]) Len() int {
	if c == nil {
		return 0
	}
	now := time.Now()
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.ttl <= 0 {
		return len(c.items)
	}
	count := 0
	for _, entry := range c.items {
		if !c.expired(entry, now) {
			count++
		}
	}
	return count
}
