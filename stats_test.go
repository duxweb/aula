package aula_test

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/duxweb/aula"
)

type memoryStatsStore struct {
	mu      sync.Mutex
	fail    bool
	points  map[string]aula.StatPoint
	pruned  int64
	flushes int
}

func newMemoryStatsStore() *memoryStatsStore {
	return &memoryStatsStore{points: make(map[string]aula.StatPoint)}
}

func (m *memoryStatsStore) key(d, metric, dim, dimVal, gran, bucket string) string {
	return d + "|" + metric + "|" + dim + "|" + dimVal + "|" + gran + "|" + bucket
}

func (m *memoryStatsStore) FlushStats(_ context.Context, deltas []aula.StatDelta) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail {
		return errors.New("db unavailable")
	}
	m.flushes++
	for _, d := range deltas {
		k := m.key(d.Domain, d.Metric, d.Dim, d.DimValue, d.Granularity, d.Bucket)
		pt, ok := m.points[k]
		if !ok {
			pt = aula.StatPoint{Domain: d.Domain, Metric: d.Metric, Dim: d.Dim, DimValue: d.DimValue, Granularity: d.Granularity, Bucket: d.Bucket}
		}
		pt.Add(d)
		m.points[k] = pt
	}
	return nil
}

func (m *memoryStatsStore) QueryStats(_ context.Context, q aula.StatQuery) ([]aula.StatPoint, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []aula.StatPoint
	for _, pt := range m.points {
		if q.Domain != "" && pt.Domain != q.Domain {
			continue
		}
		if q.Metric != "" && pt.Metric != q.Metric {
			continue
		}
		if q.Dim != "" && pt.Dim != q.Dim {
			continue
		}
		if q.DimValue != "" && pt.DimValue != q.DimValue {
			continue
		}
		if q.Granularity != "" && pt.Granularity != q.Granularity {
			continue
		}
		if q.From != "" && pt.Bucket < q.From {
			continue
		}
		if q.To != "" && pt.Bucket > q.To {
			continue
		}
		out = append(out, pt)
	}
	return out, nil
}

func (m *memoryStatsStore) PruneStats(_ context.Context, granularity, beforeBucket string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var removed int64
	for k, pt := range m.points {
		if pt.Granularity == granularity && pt.Bucket < beforeBucket {
			delete(m.points, k)
			removed++
		}
	}
	m.pruned += removed
	return removed, nil
}

func TestStatsMultiDomainMultiDimUVAndFlush(t *testing.T) {
	app := aula.New()
	store := newMemoryStatsStore()
	stats := app.Kit().Stats()
	stats.SetStore(store)
	stats.SetRegionResolver(func(_ context.Context, ip string) string {
		if ip == "1.2.3.4" {
			return "CN-ZJ"
		}
		return "US"
	})

	ctx := context.Background()
	at := time.Date(2026, 12, 8, 21, 15, 0, 0, time.UTC)

	// Record article views across orthogonal dims (target + region + total)
	// Same IP twice -> PV=2, UV=1; second IP -> PV=3, UV=2.
	for _, tc := range []struct {
		ip  string
		val int64
	}{
		{"1.2.3.4", 20},
		{"1.2.3.4", 40},
		{"5.6.7.8", 10},
	} {
		region := stats.ResolveRegion(ctx, tc.ip)
		stats.Record(ctx, aula.StatHit{
			Domain:    "cms.article",
			Metric:    "view",
			Value:     tc.val,
			HasValue:  true,
			UniqueKey: tc.ip,
			Hourly:    true,
			Dims: map[string]string{
				"total":  "",
				"target": "42",
				"region": region,
			},
			At: at,
		})
	}

	// Query BEFORE flush should see live in-memory deltas.
	live, err := stats.Query(ctx, aula.StatQuery{Domain: "cms.article", Metric: "view", Dim: "total", Granularity: aula.StatDay})
	if err != nil {
		t.Fatalf("query live: %v", err)
	}
	if len(live) != 1 || live[0].PV != 3 || live[0].UV != 2 || live[0].SumValue != 70 || live[0].MinValue != 10 || live[0].MaxValue != 40 {
		t.Fatalf("unexpected live total point: %+v", live)
	}

	// "target" is high-cardinality so default Hourly skips it, while "total" and "region" get hourly buckets.
	targetHourly, err := stats.Query(ctx, aula.StatQuery{Domain: "cms.article", Metric: "view", Dim: "target", Granularity: aula.StatHour})
	if err != nil {
		t.Fatalf("query target hourly: %v", err)
	}
	if len(targetHourly) != 0 {
		t.Fatalf("expected target dim to skip hourly by default, got %+v", targetHourly)
	}
	totalHourly, err := stats.Query(ctx, aula.StatQuery{Domain: "cms.article", Metric: "view", Dim: "total", Granularity: aula.StatHour})
	if err != nil || len(totalHourly) != 1 || totalHourly[0].Bucket != "2026-12-08 21" || totalHourly[0].PV != 3 {
		t.Fatalf("unexpected total hourly: %+v, err=%v", totalHourly, err)
	}

	// Simulate flush failure -> deltas must be re-merged and survive next flush.
	store.fail = true
	if err := stats.Flush(ctx); err == nil {
		t.Fatal("expected flush error")
	}
	store.fail = false
	if err := stats.Flush(ctx); err != nil {
		t.Fatalf("second flush: %v", err)
	}

	regions, err := stats.Query(ctx, aula.StatQuery{Domain: "cms.article", Metric: "view", Dim: "region", Granularity: aula.StatDay})
	if err != nil || len(regions) != 2 {
		t.Fatalf("expected 2 region buckets, got %+v, err=%v", regions, err)
	}

	// Prune hourly buckets older than 2026-12-09 00.
	pruned, err := stats.Prune(ctx, aula.StatHour, "2026-12-09 00")
	if err != nil || pruned < 2 {
		t.Fatalf("expected >=2 pruned hourly rows, got %d, err=%v", pruned, err)
	}
}

func TestStatsConcurrentRecordAndFlush(t *testing.T) {
	app := aula.New()
	store := newMemoryStatsStore()
	stats := app.Kit().Stats()
	stats.SetStore(store)

	ctx := context.Background()
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for range 50 {
				stats.Record(ctx, aula.StatHit{
					Domain: "api",
					Metric: "request",
					Value:  int64(id + 1),
					Dims:   map[string]string{"total": ""},
				})
			}
		}(g)
	}
	wg.Wait()
	if err := stats.Flush(ctx); err != nil {
		t.Fatalf("flush: %v", err)
	}
	pts, err := stats.Query(ctx, aula.StatQuery{Domain: "api", Metric: "request", Dim: "total"})
	if err != nil || len(pts) != 1 || pts[0].PV != 400 {
		t.Fatalf("expected PV=400, got %+v, err=%v", pts, err)
	}
}

func TestStatsConcurrentUniqueVisitors(t *testing.T) {
	stats := aula.New().Kit().Stats()
	ctx := t.Context()
	at := time.Now()
	for i := range 100 {
		hit := aula.StatHit{Domain: "posts", Metric: "views", UniqueKey: strconv.Itoa(i), At: at}
		var wg sync.WaitGroup
		start := make(chan struct{})
		for range 32 {
			wg.Go(func() { <-start; stats.Record(ctx, hit) })
		}
		close(start)
		wg.Wait()
	}
	points, err := stats.Query(ctx, aula.StatQuery{Domain: "posts"})
	if err != nil || len(points) != 1 || points[0].PV != 3200 || points[0].UV != 100 {
		t.Fatalf("concurrent visits = %+v, err = %v", points, err)
	}
}

type pausedStatsStore struct {
	*memoryStatsStore
	started chan struct{}
	resume  chan struct{}
}

func (s *pausedStatsStore) FlushStats(ctx context.Context, deltas []aula.StatDelta) error {
	close(s.started)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.resume:
		return s.memoryStatsStore.FlushStats(ctx, deltas)
	}
}

func TestStatsQueryDuringFlush(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run("fail="+strconv.FormatBool(fail), func(t *testing.T) {
			stats := aula.New().Kit().Stats()
			store := &pausedStatsStore{newMemoryStatsStore(), make(chan struct{}), make(chan struct{})}
			store.fail = fail
			stats.SetStore(store)
			ctx := t.Context()
			hit := aula.StatHit{Domain: "posts", Metric: "views", At: time.Now(), HasValue: true}
			stats.Record(ctx, hit)
			done := make(chan error, 1)
			go func() { done <- stats.Flush(ctx) }()
			<-store.started
			hit.Value = -5
			stats.Record(ctx, hit)
			wait, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
			defer cancel()
			if _, err := stats.Query(wait, aula.StatQuery{}); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("expected query timeout during flush, got %v", err)
			}
			close(store.resume)
			if err := <-done; (err != nil) != fail {
				t.Fatalf("flush error = %v", err)
			}
			points, err := stats.Query(ctx, aula.StatQuery{})
			if err != nil || len(points) != 1 || points[0].PV != 2 || points[0].MinValue != -5 || points[0].MaxValue != 0 || !points[0].HasValue {
				t.Fatalf("after flush = %+v, err = %v", points, err)
			}
		})
	}
}

// StatQuery has been usable as a map key since before batch filtering.
var _ map[aula.StatQuery]struct{}

type limitedStatsStore struct{ *memoryStatsStore }

func (s limitedStatsStore) QueryStats(_ context.Context, q aula.StatQuery) ([]aula.StatPoint, error) {
	rows := []aula.StatPoint{{DimValue: "a", PV: 5}, {DimValue: "b", PV: 2}}
	if q.Limit > 0 && q.Limit < len(rows) {
		rows = rows[:q.Limit]
	}
	return rows, nil
}

func (s limitedStatsStore) QueryStatKeys(context.Context, []aula.StatPoint) ([]aula.StatPoint, error) {
	return nil, nil
}

func TestStatsDimensionsBeforeLimitWithLegacyStore(t *testing.T) {
	stats := aula.New().Kit().Stats()
	stats.SetStore(limitedStatsStore{newMemoryStatsStore()})
	rows, err := stats.QueryDimensions(t.Context(), aula.StatQuery{Limit: 1}, []string{"b"})
	if err != nil || len(rows) != 1 || rows[0].DimValue != "b" {
		t.Fatalf("rows=%v err=%v", rows, err)
	}
}
