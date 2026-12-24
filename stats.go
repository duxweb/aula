package aula

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/duxweb/runa/cache"
	"github.com/duxweb/runa/host"
	"golang.org/x/sync/semaphore"
)

const (
	// StatDay aggregates hits by calendar date (YYYY-MM-DD).
	StatDay = "day"
	// StatHour aggregates hits by hour bucket (YYYY-MM-DD HH).
	StatHour = "hour"

	statsReadPermits         = 1 << 30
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
	HasValue    bool   `json:"-"`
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
	partition   string
	domain      string
	metric      string
	dim         string
	dimValue    string
	granularity string
	bucket      string
}

// Stats buffers multi-domain, multi-dimensional hits in memory and flushes them in batches.
type Stats struct {
	// Queries may overlap each other. Flush takes every permit to keep the
	// persisted and pending halves of a snapshot on the same side of a commit.
	// Record never waits for this gate.
	gate *semaphore.Weighted
	kit  *Kit

	mu             sync.Mutex
	pending        map[statKey]*StatDelta
	flushing       map[statKey]*StatDelta
	reserved       int // Flushing keys that do not yet have a pending entry.
	nextUVSweep    time.Time
	uvFallback     map[string]time.Time
	store          StatsStore
	regionResolver RegionResolver
}

func newStats(kit *Kit) *Stats {
	return &Stats{
		kit:        kit,
		gate:       semaphore.NewWeighted(statsReadPermits),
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

func (s *Stats) partitionKey(ctx context.Context) string {
	if s == nil || s.kit == nil {
		return ""
	}
	return s.kit.Partition(ctx)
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
	part := s.partitionKey(ctx)

	for dim, dimValue := range dims {
		dim = strings.TrimSpace(dim)
		if dim == "" {
			continue
		}
		dimValue = strings.TrimSpace(dimValue)

		dayUV := int64(0)
		if uniqueKey != "" && s.markUnique(ctx, part, domain, metric, dim, dimValue, StatDay, dayBucket, uniqueKey, 26*time.Hour) {
			dayUV = 1
		}
		s.addDelta(statKey{
			partition:   part,
			domain:      domain,
			metric:      metric,
			dim:         dim,
			dimValue:    dimValue,
			granularity: StatDay,
			bucket:      dayBucket,
		}, count, dayUV, hit.Value, hasValue)

		if hit.Hourly && shouldRecordHourly(dim, hit.HourlyDims) {
			hourUV := int64(0)
			if uniqueKey != "" && s.markUnique(ctx, part, domain, metric, dim, dimValue, StatHour, hourBucket, uniqueKey, 2*time.Hour) {
				hourUV = 1
			}
			s.addDelta(statKey{
				partition:   part,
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
		// Reserve capacity for a failed flush without blocking new hits.
		if _, inFlight := s.flushing[key]; inFlight {
			s.reserved--
		} else if len(s.pending)+s.reserved >= statsMaxPendingKeys {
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
	item.merge(StatDelta{PV: pv, UV: uv, SumValue: value, MinValue: value, MaxValue: value, HasValue: hasValue})
}

func (d *StatDelta) merge(add StatDelta) {
	d.PV += add.PV
	d.UV += add.UV
	if !add.HasValue {
		return
	}
	d.SumValue += add.SumValue
	if !d.HasValue || add.MinValue < d.MinValue {
		d.MinValue = add.MinValue
	}
	if !d.HasValue || add.MaxValue > d.MaxValue {
		d.MaxValue = add.MaxValue
	}
	d.HasValue = true
}

// Add merges a delta for the same bucket, including valid zero and negative samples.
func (pt *StatPoint) Add(add StatDelta) {
	d := StatDelta{PV: pt.PV, UV: pt.UV, SumValue: pt.SumValue, MinValue: pt.MinValue, MaxValue: pt.MaxValue,
		HasValue: pt.HasValue || pt.MinValue != 0 || pt.MaxValue != 0 || pt.SumValue != 0}
	d.merge(add)
	pt.PV, pt.UV, pt.SumValue, pt.MinValue, pt.MaxValue, pt.HasValue = d.PV, d.UV, d.SumValue, d.MinValue, d.MaxValue, d.HasValue
}

func (s *Stats) markUnique(ctx context.Context, part, domain, metric, dim, dimValue, granularity, bucket, uniqueKey string, ttl time.Duration) bool {
	sum := sha256.Sum256([]byte(uniqueKey))
	prefix := "aula:stats:uv:"
	if part != "" {
		partSum := sha256.Sum256([]byte(part))
		prefix = "aula:stats:uvp:" + hex.EncodeToString(partSum[:8]) + ":"
	}
	key := prefix + domain + ":" + metric + ":" + dim + ":" + dimValue + ":" + granularity + ":" + bucket + ":" + hex.EncodeToString(sum[:8])

	if s.kit != nil && s.kit.cache != nil {
		if pool, err := s.kit.cache.Of[string]("default"); err == nil && pool != nil {
			if setter, ok := pool.(cache.ConditionalSetter[string]); ok {
				if first, err := setter.SetIfAbsent(ctx, key, "1", ttl); err == nil {
					return first
				}
			}
		}
	}

	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if exp, ok := s.uvFallback[key]; ok && now.Before(exp) {
		return false
	}
	if len(s.uvFallback) >= statsMaxPendingKeys && !now.Before(s.nextUVSweep) {
		s.nextUVSweep = now.Add(time.Minute)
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
	if s == nil || s.gate == nil {
		return nil
	}
	if err := s.gate.Acquire(ctx, statsReadPermits); err != nil {
		return err
	}
	defer s.gate.Release(statsReadPermits)
	s.mu.Lock()
	store := s.store
	if store == nil || len(s.pending) == 0 {
		s.mu.Unlock()
		return nil
	}
	batch := s.pending
	s.flushing, s.reserved = batch, len(batch)
	s.pending = make(map[statKey]*StatDelta)
	s.mu.Unlock()

	byPart := make(map[string]map[statKey]*StatDelta)
	for key, item := range batch {
		if byPart[key.partition] == nil {
			byPart[key.partition] = make(map[statKey]*StatDelta)
		}
		byPart[key.partition][key] = item
	}

	var failed []map[statKey]*StatDelta
	var errs []error
	for part, partBatch := range byPart {
		partCtx, ok, err := s.kit.enterPartition(ctx, part)
		if !ok {
			errs = append(errs, fmt.Errorf("aula: stats flush requires SetPartitionEnter for partition %q", part))
			failed = append(failed, partBatch)
			continue
		}
		if err != nil {
			if errors.Is(err, ErrPartitionNotFound) {
				continue
			}
			errs = append(errs, err)
			failed = append(failed, partBatch)
			continue
		}
		deltas := make([]StatDelta, 0, len(partBatch))
		for _, item := range partBatch {
			deltas = append(deltas, *item)
		}
		if err := store.FlushStats(partCtx, deltas); err != nil {
			errs = append(errs, err)
			failed = append(failed, partBatch)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.flushing, s.reserved = nil, 0
	for _, partBatch := range failed {
		for key, delta := range partBatch {
			if existing := s.pending[key]; existing != nil {
				existing.merge(*delta)
			} else {
				s.pending[key] = delta
			}
		}
	}
	return errors.Join(errs...)
}

// A store can look up individual buckets to avoid loading an entire range
// when a pending delta could change which rows make the top N.
type statKeyReader interface {
	QueryStatKeys(context.Context, []StatPoint) ([]StatPoint, error)
}

func (k statKey) point() StatPoint {
	return StatPoint{Domain: k.domain, Metric: k.metric, Dim: k.dim, DimValue: k.dimValue, Granularity: k.granularity, Bucket: k.bucket}
}

// Query returns persisted points merged with any unflushed in-memory deltas matching query.
func (s *Stats) Query(ctx context.Context, query StatQuery) ([]StatPoint, error) {
	return s.QueryDimensions(ctx, query, nil)
}

type statDimensionReader interface {
	QueryStatDimensions(context.Context, StatQuery, []string) ([]StatPoint, error)
}

// QueryDimensions restricts results to the supplied dimension values before
// applying Limit. An empty list leaves the dimension unrestricted.
func (s *Stats) QueryDimensions(ctx context.Context, query StatQuery, values []string) ([]StatPoint, error) {
	if s == nil || s.gate == nil {
		return nil, nil
	}
	query.Granularity = strings.TrimSpace(query.Granularity)
	if query.Granularity == "" {
		query.Granularity = StatDay
	}
	if err := s.gate.Acquire(ctx, 1); err != nil {
		return nil, err
	}
	defer s.gate.Release(1)
	allowed := make(map[string]bool, len(values))
	for _, v := range values {
		allowed[v] = true
	}
	part := s.partitionKey(ctx)
	s.mu.Lock()
	store := s.store
	pending := make(map[statKey]StatDelta)
	for k, d := range s.pending {
		if k.partition == part && matchesStatQuery(k, query) && (len(allowed) == 0 || allowed[k.dimValue]) {
			pending[k] = *d
		}
	}
	s.mu.Unlock()
	merged := make(map[statKey]StatPoint)
	addStored := func(rows []StatPoint) {
		for _, pt := range rows {
			if len(allowed) > 0 && !allowed[pt.DimValue] {
				continue
			}
			k := statKey{partition: part, domain: pt.Domain, metric: pt.Metric, dim: pt.Dim, dimValue: pt.DimValue, granularity: pt.Granularity, bucket: pt.Bucket}
			merged[k] = pt
		}
	}
	if store != nil {
		read := query
		keys, canLookup := store.(statKeyReader)
		dimensions, canFilter := store.(statDimensionReader)
		if (!canLookup && len(pending) > 0) || (!canFilter && len(allowed) > 0) {
			read.Limit = 0
		}
		var stored []StatPoint
		var err error
		if canFilter && len(allowed) > 0 {
			stored, err = dimensions.QueryStatDimensions(ctx, read, values)
		} else {
			stored, err = store.QueryStats(ctx, read)
		}
		if err != nil {
			return nil, err
		}
		addStored(stored)
		if canLookup && read.Limit > 0 && len(stored) == read.Limit {
			var missing []StatPoint
			for k := range pending {
				if _, ok := merged[k]; !ok {
					missing = append(missing, k.point())
				}
			}
			if len(missing) > 0 {
				extra, err := keys.QueryStatKeys(ctx, missing)
				if err != nil {
					return nil, err
				}
				addStored(extra)
			}
		}
	}
	for k, d := range pending {
		pt, ok := merged[k]
		if !ok {
			pt = k.point()
		}
		pt.Add(d)
		merged[k] = pt
	}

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
		if out[i].DimValue != out[j].DimValue {
			return out[i].DimValue < out[j].DimValue
		}
		if out[i].Domain != out[j].Domain {
			return out[i].Domain < out[j].Domain
		}
		if out[i].Metric != out[j].Metric {
			return out[i].Metric < out[j].Metric
		}
		return out[i].Dim < out[j].Dim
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
