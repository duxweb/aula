package aula

import (
	"context"
	"errors"
	"sync"
	"time"
)

type cacheEntry[V any] struct {
	val       V
	expiresAt time.Time
	seq       uint64
}

type cacheCall[V any] struct {
	done        chan struct{}
	val         V
	err         error
	invalidated bool
}

// Cache is a concurrency-safe generic in-memory TTL cache with bounded size
// and per-key singleflight deduplication.
type Cache[K comparable, V any] struct {
	mu         sync.RWMutex
	maxEntries int
	ttl        time.Duration
	gen        uint64
	seq        uint64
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

func (c *Cache[K, V]) expired(entry cacheEntry[V], now time.Time) bool {
	return c.ttl > 0 && !now.Before(entry.expiresAt)
}

// Get returns the cached value for key if present and unexpired.
func (c *Cache[K, V]) Get(key K) (V, bool) {
	var zero V
	if c == nil {
		return zero, false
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
	now := time.Now()
	c.mu.Lock()
	if call, ok := c.inflight[key]; ok {
		call.invalidated = true
		delete(c.inflight, key)
	}
	c.setLocked(key, val, now)
	c.mu.Unlock()
}

func (c *Cache[K, V]) setLocked(key K, val V, now time.Time) {
	if c.items == nil {
		c.items = make(map[K]cacheEntry[V])
	}
	if _, exists := c.items[key]; !exists && c.maxEntries > 0 && len(c.items) >= c.maxEntries {
		c.evictLocked(now)
	}
	c.seq++
	var expiresAt time.Time
	if c.ttl > 0 {
		expiresAt = now.Add(c.ttl)
	}
	c.items[key] = cacheEntry[V]{
		val:       val,
		expiresAt: expiresAt,
		seq:       c.seq,
	}
}

func (c *Cache[K, V]) evictLocked(now time.Time) {
	if c.ttl > 0 {
		for k, v := range c.items {
			if c.expired(v, now) {
				delete(c.items, k)
			}
		}
	}
	for len(c.items) >= c.maxEntries && len(c.items) > 0 {
		var oldestKey K
		var oldest cacheEntry[V]
		first := true
		for k, v := range c.items {
			if first ||
				(c.ttl > 0 && v.expiresAt.Before(oldest.expiresAt)) ||
				((c.ttl <= 0 || v.expiresAt.Equal(oldest.expiresAt)) && v.seq < oldest.seq) {
				oldestKey = k
				oldest = v
				first = false
			}
		}
		if !first {
			delete(c.items, oldestKey)
		}
	}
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
		val := entry.val
		c.mu.Unlock()
		return val, nil
	}
	if c.inflight == nil {
		c.inflight = make(map[K]*cacheCall[V])
	}
	if call, ok := c.inflight[key]; ok {
		c.mu.Unlock()
		if ctx == nil {
			<-call.done
			return call.val, call.err
		}
		select {
		case <-call.done:
			return call.val, call.err
		case <-ctx.Done():
			return zero, ctx.Err()
		}
	}
	call := &cacheCall[V]{done: make(chan struct{})}
	startGen := c.gen
	c.inflight[key] = call
	c.mu.Unlock()

	loadCtx := ctx
	if loadCtx != nil {
		loadCtx = context.WithoutCancel(loadCtx)
	}

	go func() {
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

	if ctx == nil {
		<-call.done
		return call.val, call.err
	}
	select {
	case <-call.done:
		return call.val, call.err
	case <-ctx.Done():
		return zero, ctx.Err()
	}
}

// Delete removes key from the cache and detaches any in-flight load for key.
func (c *Cache[K, V]) Delete(key K) {
	if c == nil {
		return
	}
	c.mu.Lock()
	delete(c.items, key)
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
			delete(c.items, k)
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
