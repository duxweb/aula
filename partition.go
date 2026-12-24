package aula

import (
	"context"
	"errors"
	"sync/atomic"
)

// ErrPartitionNotFound is returned by PartitionEnterFunc when a partition has
// been deleted or retired so Stats.Flush drops stale deltas instead of retrying.
var ErrPartitionNotFound = errors.New("aula: partition not found")

// PartitionFunc identifies the logical data partition (such as a database or
// schema) that a context operates on. Hosts that route databases by context
// register it via Kit.SetPartition; without one, every context shares "".
type PartitionFunc func(context.Context) string

// PartitionEnterFunc builds a derived context bound to the named partition,
// used by background jobs such as Stats.Flush when writing per-partition data.
// Returning ErrPartitionNotFound (or wrapping it) indicates the partition no
// longer exists so Stats.Flush drops stale deltas for it.
type PartitionEnterFunc func(ctx context.Context, partition string) (context.Context, error)

type partitionState struct {
	keyFn   atomic.Pointer[PartitionFunc]
	enterFn atomic.Pointer[PartitionEnterFunc]
}

// SetPartition registers the function used to identify the active data
// partition from a context. Passing nil clears any previously registered
// function. All module Kits share the same partition configuration.
//
// Hosts that register SetPartition MUST also register SetPartitionEnter so
// background Stats.Flush can enter each partition (otherwise non-empty
// partition deltas fail closed and remain queued up to statsMaxPendingKeys).
// Multi-partition hosts should invoke Kit.Stats().Prune per partition in their
// own scheduled maintenance tasks.
func (kit *Kit) SetPartition(fn PartitionFunc) {
	if kit == nil || kit.partition == nil {
		return
	}
	if fn == nil {
		kit.partition.keyFn.Store(nil)
		return
	}
	copyFn := fn
	kit.partition.keyFn.Store(&copyFn)
}

// Partition returns the logical data partition name for ctx.
// When no partition function is registered, or ctx is nil, it returns "".
func (kit *Kit) Partition(ctx context.Context) string {
	if kit == nil || kit.partition == nil || ctx == nil {
		return ""
	}
	fn := kit.partition.keyFn.Load()
	if fn == nil || *fn == nil {
		return ""
	}
	return (*fn)(ctx)
}

// SetPartitionEnter registers the callback that derives a context bound to a
// named partition for background tasks such as Stats.Flush. Passing nil clears
// any previously registered callback.
func (kit *Kit) SetPartitionEnter(fn PartitionEnterFunc) {
	if kit == nil || kit.partition == nil {
		return
	}
	if fn == nil {
		kit.partition.enterFn.Store(nil)
		return
	}
	copyFn := fn
	kit.partition.enterFn.Store(&copyFn)
}

func (kit *Kit) enterPartition(ctx context.Context, partition string) (context.Context, bool, error) {
	if partition == "" {
		return ctx, true, nil
	}
	if kit == nil || kit.partition == nil {
		return nil, false, nil
	}
	fn := kit.partition.enterFn.Load()
	if fn == nil || *fn == nil {
		return nil, false, nil
	}
	partCtx, err := (*fn)(ctx, partition)
	return partCtx, true, err
}
