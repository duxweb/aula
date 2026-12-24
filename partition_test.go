package aula

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type testPartitionKey struct{}

func withTestPartition(ctx context.Context, part string) context.Context {
	return context.WithValue(ctx, testPartitionKey{}, part)
}

func testPartitionFrom(ctx context.Context) string {
	part, _ := ctx.Value(testPartitionKey{}).(string)
	return part
}

func TestKitPartitionSharedAcrossModuleKits(t *testing.T) {
	app := New()
	root := app.Kit()
	mod := root.forModule("demo")

	if got := root.Partition(withTestPartition(context.Background(), "tenant-1")); got != "" {
		t.Fatalf("default partition = %q, want empty", got)
	}
	root.SetPartition(testPartitionFrom)
	if got := mod.Partition(withTestPartition(context.Background(), "tenant-1")); got != "tenant-1" {
		t.Fatalf("module kit partition = %q, want tenant-1", got)
	}
	mod.SetPartition(nil)
	if got := root.Partition(withTestPartition(context.Background(), "tenant-1")); got != "" {
		t.Fatalf("after clear partition = %q, want empty", got)
	}
}

func TestRealtimePartitionIsolation(t *testing.T) {
	app := New()
	kit := app.Kit()
	kit.SetPartition(testPartitionFrom)

	clientA := &realtimeClient{partition: "a", admin: "1", messages: make(chan realtimeDelivery, 4)}
	clientB := &realtimeClient{partition: "b", admin: "1", messages: make(chan realtimeDelivery, 4)}
	clientP := &realtimeClient{partition: "", admin: "1", messages: make(chan realtimeDelivery, 4)}

	kit.realtime.mu.Lock()
	kit.realtime.clients[clientA] = struct{}{}
	kit.realtime.clients[clientB] = struct{}{}
	kit.realtime.clients[clientP] = struct{}{}
	kit.realtime.mu.Unlock()

	ctxA := withTestPartition(context.Background(), "a")
	ctxB := withTestPartition(context.Background(), "b")
	ctxC := withTestPartition(context.Background(), "c")

	if !kit.ConnectedContext(ctxA, "1") || !kit.ConnectedContext(ctxB, "1") || kit.ConnectedContext(ctxC, "1") {
		t.Fatalf("ConnectedContext mismatch: a=%v b=%v c=%v", kit.ConnectedContext(ctxA, "1"), kit.ConnectedContext(ctxB, "1"), kit.ConnectedContext(ctxC, "1"))
	}

	// Targeted publish reaches only admin "1" in partition "a".
	if err := kit.Publish(ctxA, RealtimeMessage{Channel: "system/notices", Type: "created", Recipients: []string{"1"}, Payload: "secret-a"}); err != nil {
		t.Fatal(err)
	}
	// Broadcast publish reaches only partition "a".
	if err := kit.PublishResource(ctxA, "orders", "updated", 42); err != nil {
		t.Fatal(err)
	}

	if got := len(clientA.messages); got != 2 {
		t.Fatalf("clientA got %d messages, want 2", got)
	}
	if got := len(clientB.messages); got != 0 {
		t.Fatalf("clientB leaked %d messages from partition A", got)
	}
	if got := len(clientP.messages); got != 0 {
		t.Fatalf("platform client leaked %d messages from partition A", got)
	}
}

type partitionRecordingStatsStore struct {
	mu      sync.Mutex
	flushed map[string][]StatDelta
	failOn  string
}

func (s *partitionRecordingStatsStore) FlushStats(ctx context.Context, deltas []StatDelta) error {
	part := testPartitionFrom(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failOn != "" && part == s.failOn {
		return errors.New("flush failed for " + part)
	}
	if s.flushed == nil {
		s.flushed = make(map[string][]StatDelta)
	}
	s.flushed[part] = append(s.flushed[part], deltas...)
	return nil
}

func (s *partitionRecordingStatsStore) QueryStats(context.Context, StatQuery) ([]StatPoint, error) {
	return nil, nil
}

func (s *partitionRecordingStatsStore) PruneStats(context.Context, string, string) (int64, error) {
	return 0, nil
}

func TestStatsPartitionIsolationAndFlush(t *testing.T) {
	app := New()
	kit := app.Kit()
	kit.SetPartition(testPartitionFrom)

	store := &partitionRecordingStatsStore{}
	kit.SetStatsStore(store)

	ctxA := withTestPartition(context.Background(), "a")
	ctxB := withTestPartition(context.Background(), "b")
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

	kit.Stats().Record(ctxA, StatHit{Domain: "api", Metric: "req", Dims: map[string]string{"app": "ak_a"}, UniqueKey: "same-user", At: now})
	kit.Stats().Record(ctxB, StatHit{Domain: "api", Metric: "req", Dims: map[string]string{"app": "ak_b"}, UniqueKey: "same-user", At: now})

	// Query in partition A must only see partition A pending deltas and UV=1.
	ptsA, err := kit.Stats().Query(ctxA, StatQuery{Domain: "api", Metric: "req", Dim: "app"})
	if err != nil {
		t.Fatal(err)
	}
	if len(ptsA) != 1 || ptsA[0].DimValue != "ak_a" || ptsA[0].PV != 1 || ptsA[0].UV != 1 {
		t.Fatalf("partition A stats = %+v, want single ak_a PV=1 UV=1", ptsA)
	}
	ptsB, err := kit.Stats().Query(ctxB, StatQuery{Domain: "api", Metric: "req", Dim: "app"})
	if err != nil {
		t.Fatal(err)
	}
	if len(ptsB) != 1 || ptsB[0].DimValue != "ak_b" || ptsB[0].PV != 1 || ptsB[0].UV != 1 {
		t.Fatalf("partition B stats = %+v, want single ak_b PV=1 UV=1", ptsB)
	}

	// Without SetPartitionEnter, Flush must fail-closed and never write non-empty partitions to default DB.
	if err := kit.Stats().Flush(context.Background()); err == nil || !strings.Contains(err.Error(), "SetPartitionEnter") {
		t.Fatalf("Flush without SetPartitionEnter err = %v, want SetPartitionEnter error", err)
	}
	store.mu.Lock()
	if len(store.flushed) != 0 {
		store.mu.Unlock()
		t.Fatalf("unexpected flush without SetPartitionEnter: %+v", store.flushed)
	}
	store.mu.Unlock()

	// Register SetPartitionEnter and simulate failure on partition B only.
	kit.SetPartitionEnter(func(ctx context.Context, partition string) (context.Context, error) {
		return withTestPartition(ctx, partition), nil
	})
	store.failOn = "b"
	if err := kit.Stats().Flush(context.Background()); err == nil {
		t.Fatal("expected Flush error for partition b")
	}

	store.mu.Lock()
	flushedA := slices.Clone(store.flushed["a"])
	flushedB := slices.Clone(store.flushed["b"])
	store.mu.Unlock()
	if len(flushedA) != 1 || flushedA[0].DimValue != "ak_a" {
		t.Fatalf("expected partition A flushed, got %+v", flushedA)
	}
	if len(flushedB) != 0 {
		t.Fatalf("expected partition B not flushed, got %+v", flushedB)
	}

	// Partition B must still be pending while partition A is gone.
	if ptsA, _ = kit.Stats().Query(ctxA, StatQuery{Domain: "api", Metric: "req", Dim: "app"}); len(ptsA) != 0 {
		t.Fatalf("expected partition A pending cleared after flush, got %+v", ptsA)
	}
	if ptsB, _ = kit.Stats().Query(ctxB, StatQuery{Domain: "api", Metric: "req", Dim: "app"}); len(ptsB) != 1 {
		t.Fatalf("expected partition B pending retained after failed flush, got %+v", ptsB)
	}
}

func TestStatsDropsDeletedPartitionsOnErrPartitionNotFound(t *testing.T) {
	app := New()
	kit := app.Kit()
	kit.SetPartition(testPartitionFrom)
	kit.SetPartitionEnter(func(ctx context.Context, partition string) (context.Context, error) {
		if partition == "dead" {
			return nil, fmt.Errorf("deleted tenant: %w", ErrPartitionNotFound)
		}
		return withTestPartition(ctx, partition), nil
	})

	store := &partitionRecordingStatsStore{}
	kit.SetStatsStore(store)

	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	kit.Stats().Record(withTestPartition(context.Background(), "alive"), StatHit{Domain: "api", Metric: "req", Hourly: true, At: now})
	kit.Stats().Record(withTestPartition(context.Background(), "dead"), StatHit{Domain: "api", Metric: "req", Hourly: true, At: now})

	if err := kit.Stats().Flush(context.Background()); err != nil {
		t.Fatalf("Flush returned error for deleted partition: %v", err)
	}
	store.mu.Lock()
	flushedAlive := len(store.flushed["alive"])
	flushedDead := len(store.flushed["dead"])
	store.mu.Unlock()
	if flushedAlive != 2 || flushedDead != 0 {
		t.Fatalf("unexpected flushed counts: alive=%d dead=%d", flushedAlive, flushedDead)
	}
	if pts, _ := kit.Stats().Query(withTestPartition(context.Background(), "dead"), StatQuery{Domain: "api", Metric: "req"}); len(pts) != 0 {
		t.Fatalf("expected dead partition pending deltas dropped, got %+v", pts)
	}
}

func TestStatsMarkUniqueNoCrossPartitionColonCollision(t *testing.T) {
	app := New()
	kit := app.Kit()
	kit.SetPartition(testPartitionFrom)

	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	// Default partition with DimValue containing ":" vs non-empty partition "a".
	// Without a distinct fixed-length partition prefix, both keys would share the same colon layout.
	kit.Stats().Record(context.Background(), StatHit{
		Domain: "a", Metric: "b", Dims: map[string]string{"c": "d:e"}, UniqueKey: "same-user", At: now,
	})
	kit.Stats().Record(withTestPartition(context.Background(), "a"), StatHit{
		Domain: "b", Metric: "c", Dims: map[string]string{"d": "e"}, UniqueKey: "same-user", At: now,
	})

	ptsDefault, err := kit.Stats().Query(context.Background(), StatQuery{Domain: "a", Metric: "b", Dim: "c"})
	if err != nil {
		t.Fatal(err)
	}
	if len(ptsDefault) != 1 || ptsDefault[0].UV != 1 {
		t.Fatalf("default partition UV = %+v, want 1", ptsDefault)
	}
	ptsA, err := kit.Stats().Query(withTestPartition(context.Background(), "a"), StatQuery{Domain: "b", Metric: "c", Dim: "d"})
	if err != nil {
		t.Fatal(err)
	}
	if len(ptsA) != 1 || ptsA[0].UV != 1 {
		t.Fatalf("partition A UV = %+v, want 1", ptsA)
	}
}

func TestBrandingCachePartitionIsolation(t *testing.T) {
	app := New()
	kit := app.Kit()
	kit.SetPartition(testPartitionFrom)

	titles := map[string]string{"a": "Brand A", "b": "Brand B"}
	if err := Handle(kit, SettingsGet, func(ctx context.Context, _ SettingValuesInput) (map[string]string, error) {
		return map[string]string{"site.title": titles[testPartitionFrom(ctx)]}, nil
	}); err != nil {
		t.Fatal(err)
	}

	ctxA := withTestPartition(context.Background(), "a")
	ctxB := withTestPartition(context.Background(), "b")

	if got := app.branding(ctxA)["site.title"]; got != "Brand A" {
		t.Fatalf("brand A = %q, want Brand A", got)
	}
	if got := app.branding(ctxB)["site.title"]; got != "Brand B" {
		t.Fatalf("brand B = %q, want Brand B", got)
	}

	// Mutate both upstream titles, then invalidate only partition A.
	titles["a"] = "Brand A v2"
	titles["b"] = "Brand B v2"
	kit.InvalidateBrandingContext(ctxA)

	if got := app.branding(ctxA)["site.title"]; got != "Brand A v2" {
		t.Fatalf("brand A after invalidation = %q, want Brand A v2", got)
	}
	if got := app.branding(ctxB)["site.title"]; got != "Brand B" {
		t.Fatalf("brand B unexpectedly evicted: got %q, want Brand B", got)
	}

	// Full invalidation clears all partitions.
	kit.InvalidateBranding()
	if got := app.branding(ctxB)["site.title"]; got != "Brand B v2" {
		t.Fatalf("brand B after full invalidation = %q, want Brand B v2", got)
	}
}
