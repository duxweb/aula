package aula

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/duxweb/runa/host"
)

const (
	// StatDay aggregates hits by calendar date (YYYY-MM-DD).
	StatDay = "day"
	// StatHour aggregates hits by hour bucket (YYYY-MM-DD HH).
	StatHour = "hour"

	statsMaxPendingKeys      = 100_000
	statsDefaultFlushEvery   = time.Minute
	statsDefaultHourlyRetain = 30 * 24 * time.Hour
)

// StatHit describes a single metric event recorded into one or more orthogonal dimensions.
type StatHit struct {
	Domain     string
	Metric     string
	Dims       map[string]string
	Count      int64
	Value      int64
	HasValue   bool
	UniqueKey  string
	Hourly     bool
	HourlyDims []string
	At         time.Time
}

// StatDelta is an aggregated counter delta flushed to a StatsStore.
type StatDelta struct {
	Domain      string
	Metric      string
	Dim         string
	DimValue    string
	Granularity string
	Bucket      string
	PV          int64
	UV          int64
	SumValue    int64
	MinValue    int64
	MaxValue    int64
	HasValue    bool
}

// StatQuery filters persisted and pending multi-dimensional stats.
type StatQuery struct {
	Domain      string
	Metric      string
	Dim         string
	DimValue    string
	Granularity string
	From        string
	To          string
	Limit       int
}

// StatPoint is a single aggregated point returned by Stats.Query.
type StatPoint struct {
	Domain      string `json:"domain"`
	Metric      string `json:"metric"`
	Dim         string `json:"dim"`
	DimValue    string `json:"dim_value"`
	Granularity string `json:"granularity"`
	Bucket      string `json:"bucket"`
	PV          int64  `json:"pv"`
	UV          int64  `json:"uv"`
	SumValue    int64  `json:"sum_value"`
	MinValue    int64  `json:"min_value"`
	MaxValue    int64  `json:"max_value"`
}

// StatsStore persists and queries aggregated multi-domain stats.
type StatsStore interface {
	FlushStats(ctx context.Context, deltas []StatDelta) error
	QueryStats(ctx context.Context, query StatQuery) ([]StatPoint, error)
	PruneStats(ctx context.Context, granularity, beforeBucket string) (int64, error)
}

// RegionResolver maps a client IP address to a region code (e.g. "CN-ZJ" or "US").
type RegionResolver func(ctx context.Context, ip string) string

type statKey struct {
	domain      string
	metric      string
	dim         string
	dimValue    string
	granularity string
	bucket      string
}

// Stats buffers multi-domain, multi-dimensional hits in memory and flushes them in batches.
type Stats struct {
	kit *Kit

	mu             sync.Mutex
	pending        map[statKey]*StatDelta
	uvFallback     map[string]time.Time
	store          StatsStore
	regionResolver RegionResolver
}

func newStats(kit *Kit) *Stats {
	return &Stats{
		kit:        kit,
		pending:    make(map[statKey]*StatDelta),
		uvFallback: make(map[string]time.Time),
	}
}

// SetStore attaches the persistence backend for Stats.
func (s *Stats) SetStore(store StatsStore) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.store = store
	s.mu.Unlock()
}

// SetRegionResolver attaches an optional IP-to-region resolver (e.g. ip2region / GeoLite2).
func (s *Stats) SetRegionResolver(resolver RegionResolver) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.regionResolver = resolver
	s.mu.Unlock()
}

// ResolveRegion resolves a region code for ip using the registered RegionResolver, if any.
func (s *Stats) ResolveRegion(ctx context.Context, ip string) string {
	if s == nil || strings.TrimSpace(ip) == "" {
		return ""
	}
	s.mu.Lock()
	resolver := s.regionResolver
	s.mu.Unlock()
	if resolver == nil {
		return ""
	}
	return strings.TrimSpace(resolver(ctx, ip))
}

// Record accumulates a hit into in-memory buckets without blocking on database I/O.
func (s *Stats) Record(ctx context.Context, hit StatHit) {
	if s == nil {
		return
	}
	domain := strings.TrimSpace(hit.Domain)
	metric := strings.TrimSpace(hit.Metric)
	if domain == "" || metric == "" {
		return
	}
	count := hit.Count
	if count <= 0 {
		count = 1
	}
	hasValue := hit.HasValue || hit.Value != 0
	at := hit.At
	if at.IsZero() {
		at = time.Now()
	}
	dims := hit.Dims
	if len(dims) == 0 {
		dims = map[string]string{"total": ""}
	}

	dayBucket := at.Format("2006-01-02")
	hourBucket := at.Format("2006-01-02 15")
	uniqueKey := strings.TrimSpace(hit.UniqueKey)

	for dim, dimValue := range dims {
		dim = strings.TrimSpace(dim)
		if dim == "" {
			continue
		}
		dimValue = strings.TrimSpace(dimValue)

		dayUV := int64(0)
		if uniqueKey != "" && s.markUnique(ctx, domain, metric, dim, dimValue, StatDay, dayBucket, uniqueKey, 26*time.Hour) {
			dayUV = 1
		}
		s.addDelta(statKey{
			domain:      domain,
			metric:      metric,
			dim:         dim,
			dimValue:    dimValue,
			granularity: StatDay,
			bucket:      dayBucket,
		}, count, dayUV, hit.Value, hasValue)

		if hit.Hourly && shouldRecordHourly(dim, hit.HourlyDims) {
			hourUV := int64(0)
			if uniqueKey != "" && s.markUnique(ctx, domain, metric, dim, dimValue, StatHour, hourBucket, uniqueKey, 2*time.Hour) {
				hourUV = 1
			}
			s.addDelta(statKey{
				domain:      domain,
				metric:      metric,
				dim:         dim,
				dimValue:    dimValue,
				granularity: StatHour,
				bucket:      hourBucket,
			}, count, hourUV, hit.Value, hasValue)
		}
	}
}

func shouldRecordHourly(dim string, explicit []string) bool {
	if len(explicit) > 0 {
		return slices.Contains(explicit, dim)
	}
	return dim != "target"
}

func (s *Stats) addDelta(key statKey, pv, uv, value int64, hasValue bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, exists := s.pending[key]
	if !exists {
		if len(s.pending) >= statsMaxPendingKeys {
			return
		}
		item = &StatDelta{
			Domain:      key.domain,
			Metric:      key.metric,
			Dim:         key.dim,
			DimValue:    key.dimValue,
			Granularity: key.granularity,
			Bucket:      key.bucket,
		}
		s.pending[key] = item
	}
	item.PV += pv
	item.UV += uv
	if hasValue {
		item.SumValue += value
		if !item.HasValue {
			item.MinValue = value
			item.MaxValue = value
			item.HasValue = true
		} else {
			if value < item.MinValue {
				item.MinValue = value
			}
			if value > item.MaxValue {
				item.MaxValue = value
			}
		}
	}
}

func (s *Stats) markUnique(ctx context.Context, domain, metric, dim, dimValue, granularity, bucket, uniqueKey string, ttl time.Duration) bool {
	sum := sha256.Sum256([]byte(uniqueKey))
	key := "aula:stats:uv:" + domain + ":" + metric + ":" + dim + ":" + dimValue + ":" + granularity + ":" + bucket + ":" + hex.EncodeToString(sum[:8])

	if s.kit != nil && s.kit.cache != nil {
		if pool, err := s.kit.cache.Of[string]("default"); err == nil && pool != nil {
			if _, ok, err := pool.Get(ctx, key); err == nil {
				if ok {
					return false
				}
				_ = pool.Set(ctx, key, "1", ttl)
				return true
			}
		}
	}

	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if exp, ok := s.uvFallback[key]; ok && now.Before(exp) {
		return false
	}
	if len(s.uvFallback) >= statsMaxPendingKeys {
		for k, exp := range s.uvFallback {
			if !now.Before(exp) {
				delete(s.uvFallback, k)
			}
		}
	}
	if len(s.uvFallback) < statsMaxPendingKeys {
		s.uvFallback[key] = now.Add(ttl)
	}
	return true
}

// Flush writes all pending in-memory deltas to the configured StatsStore.
func (s *Stats) Flush(ctx context.Context) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	store := s.store
	if store == nil || len(s.pending) == 0 {
		s.mu.Unlock()
		return nil
	}
	batch := s.pending
	s.pending = make(map[statKey]*StatDelta)
	s.mu.Unlock()

	deltas := make([]StatDelta, 0, len(batch))
	for _, item := range batch {
		deltas = append(deltas, *item)
	}
	if err := store.FlushStats(ctx, deltas); err != nil {
		s.remerge(batch)
		return err
	}
	return nil
}

func (s *Stats) remerge(batch map[statKey]*StatDelta) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, delta := range batch {
		existing, ok := s.pending[key]
		if !ok {
			if len(s.pending) >= statsMaxPendingKeys {
				continue
			}
			copied := *delta
			s.pending[key] = &copied
			continue
		}
		existing.PV += delta.PV
		existing.UV += delta.UV
		if delta.HasValue {
			existing.SumValue += delta.SumValue
			if !existing.HasValue {
				existing.MinValue = delta.MinValue
				existing.MaxValue = delta.MaxValue
				existing.HasValue = true
			} else {
				if delta.MinValue < existing.MinValue {
					existing.MinValue = delta.MinValue
				}
				if delta.MaxValue > existing.MaxValue {
					existing.MaxValue = delta.MaxValue
				}
			}
		}
	}
}

// Query returns persisted points merged with any unflushed in-memory deltas matching query.
func (s *Stats) Query(ctx context.Context, query StatQuery) ([]StatPoint, error) {
	if s == nil {
		return nil, nil
	}
	if strings.TrimSpace(query.Granularity) == "" {
		query.Granularity = StatDay
	}
	s.mu.Lock()
	store := s.store
	s.mu.Unlock()

	merged := make(map[statKey]StatPoint)
	if store != nil {
		stored, err := store.QueryStats(ctx, query)
		if err != nil {
			return nil, err
		}
		for _, pt := range stored {
			k := statKey{
				domain:      pt.Domain,
				metric:      pt.Metric,
				dim:         pt.Dim,
				dimValue:    pt.DimValue,
				granularity: pt.Granularity,
				bucket:      pt.Bucket,
			}
			merged[k] = pt
		}
	}

	s.mu.Lock()
	for k, delta := range s.pending {
		if !matchesStatQuery(k, query) {
			continue
		}
		pt, ok := merged[k]
		if !ok {
			pt = StatPoint{
				Domain:      delta.Domain,
				Metric:      delta.Metric,
				Dim:         delta.Dim,
				DimValue:    delta.DimValue,
				Granularity: delta.Granularity,
				Bucket:      delta.Bucket,
				PV:          delta.PV,
				UV:          delta.UV,
				SumValue:    delta.SumValue,
				MinValue:    delta.MinValue,
				MaxValue:    delta.MaxValue,
			}
		} else {
			pt.PV += delta.PV
			pt.UV += delta.UV
			if delta.HasValue {
				pt.SumValue += delta.SumValue
				if pt.MinValue == 0 || (delta.MinValue > 0 && delta.MinValue < pt.MinValue) {
					pt.MinValue = delta.MinValue
				}
				if delta.MaxValue > pt.MaxValue {
					pt.MaxValue = delta.MaxValue
				}
			}
		}
		merged[k] = pt
	}
	s.mu.Unlock()

	out := make([]StatPoint, 0, len(merged))
	for _, pt := range merged {
		out = append(out, pt)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Bucket != out[j].Bucket {
			return out[i].Bucket < out[j].Bucket
		}
		if out[i].PV != out[j].PV {
			return out[i].PV > out[j].PV
		}
		return out[i].DimValue < out[j].DimValue
	})
	if query.Limit > 0 && len(out) > query.Limit {
		out = out[:query.Limit]
	}
	return out, nil
}

func matchesStatQuery(k statKey, q StatQuery) bool {
	if q.Domain != "" && k.domain != q.Domain {
		return false
	}
	if q.Metric != "" && k.metric != q.Metric {
		return false
	}
	if q.Dim != "" && k.dim != q.Dim {
		return false
	}
	if q.DimValue != "" && k.dimValue != q.DimValue {
		return false
	}
	if q.Granularity != "" && k.granularity != q.Granularity {
		return false
	}
	if q.From != "" && k.bucket < q.From {
		return false
	}
	if q.To != "" && k.bucket > q.To {
		return false
	}
	return true
}

// Prune removes persisted buckets strictly older than beforeBucket for granularity.
func (s *Stats) Prune(ctx context.Context, granularity, beforeBucket string) (int64, error) {
	if s == nil {
		return 0, nil
	}
	s.mu.Lock()
	store := s.store
	s.mu.Unlock()
	if store == nil {
		return 0, nil
	}
	return store.PruneStats(ctx, granularity, beforeBucket)
}

type statsHostUnit struct {
	stats  *Stats
	mu     sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

func (u *statsHostUnit) Name() string { return "aula.stats" }

func (u *statsHostUnit) Status() host.Status {
	u.mu.Lock()
	running := u.cancel != nil
	u.mu.Unlock()
	if running {
		return host.Running
	}
	return host.Stopped
}

func (u *statsHostUnit) Start(ctx context.Context) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.cancel != nil {
		return nil
	}
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	done := make(chan struct{})
	u.cancel = cancel
	u.done = done
	go func() {
		defer close(done)
		flushTicker := time.NewTicker(statsDefaultFlushEvery)
		pruneTicker := time.NewTicker(24 * time.Hour)
		defer flushTicker.Stop()
		defer pruneTicker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-flushTicker.C:
				if err := u.stats.Flush(runCtx); err != nil && u.stats.kit != nil {
					u.stats.kit.Logger().WarnContext(runCtx, "Stats flush failed", "err", err)
				}
			case <-pruneTicker.C:
				cutoff := time.Now().Add(-statsDefaultHourlyRetain).Format("2006-01-02 15")
				if _, err := u.stats.Prune(runCtx, StatHour, cutoff); err != nil && u.stats.kit != nil {
					u.stats.kit.Logger().WarnContext(runCtx, "Stats hourly prune failed", "err", err)
				}
			}
		}
	}()
	return nil
}

func (u *statsHostUnit) Stop(ctx context.Context) error {
	u.mu.Lock()
	cancel := u.cancel
	done := u.done
	u.cancel = nil
	u.done = nil
	u.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-ctx.Done():
		}
	}
	return u.stats.Flush(ctx)
}

func (s *Stats) hostUnit() host.Unit {
	return &statsHostUnit{stats: s}
}
