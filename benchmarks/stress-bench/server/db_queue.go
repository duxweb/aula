package main

import (
	"context"
	"sync/atomic"
	"time"

	"golang.org/x/sync/semaphore"
)

// One permit covers a logical operation, including both pagination queries.
// database/sql can choose a random waiter each time it returns a connection.
// Queue equal-weight callers in arrival order before they contend for the pool.
type dbQueue struct {
	slots     *semaphore.Weighted
	waiting   atomic.Int64
	waitCount atomic.Int64
	waitNanos atomic.Int64
}

func newDBQueue(limit int) *dbQueue {
	return &dbQueue{slots: semaphore.NewWeighted(int64(limit))}
}

func withDBSlot[T any](ctx context.Context, q *dbQueue, query func(context.Context) (T, error)) (T, error) {
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	if !q.slots.TryAcquire(1) {
		start := time.Now()
		q.waitCount.Add(1)
		q.waiting.Add(1)
		err := q.slots.Acquire(ctx, 1)
		q.waiting.Add(-1)
		q.waitNanos.Add(time.Since(start).Nanoseconds())
		if err != nil {
			return zero, err
		}
	}
	defer q.slots.Release(1)
	return query(ctx)
}
