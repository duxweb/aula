package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Bound memory even for multi-hour runs. Record successful responses at
// 10 microsecond resolution up to one second and milliseconds thereafter.
const (
	requestTimeout = 10 * time.Second
	fineBuckets    = 100_000
	lastBucket     = fineBuckets + int((requestTimeout-time.Second)/time.Millisecond)
)

type endpointStats struct {
	mu                sync.Mutex
	latencies         [lastBucket + 1]int64
	okCount, errCount int64
	failures          map[string]failureWindow
}

type failureWindow struct {
	Count    int64   `json:"count"`
	FirstSec int     `json:"first_sec"`
	LastSec  int     `json:"last_sec"`
	MaxMs    float64 `json:"max_ms"`
}

// Keep diagnostics bounded. Never store arbitrary error strings, URLs, or response bodies.
func failureReason(status, want int, size int64, err error) string {
	if err != nil {
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			return "timeout"
		}
		if status == 0 {
			return "transport"
		}
		return "body_read"
	}
	if status != want {
		return "http_" + strconv.Itoa(status)
	}
	if size == 0 {
		return "empty_body"
	}
	return ""
}

func (s *endpointStats) record(elapsed time.Duration, failure string, started time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if failure != "" {
		if s.failures == nil {
			s.failures = make(map[string]failureWindow)
		}
		f := s.failures[failure]
		f.LastSec = int(time.Since(started) / time.Second)
		if f.Count == 0 {
			f.FirstSec = f.LastSec
		}
		f.MaxMs = max(f.MaxMs, round2(float64(elapsed)/float64(time.Millisecond)))
		f.Count++
		s.failures[failure] = f
		s.errCount++
		return
	}
	elapsed = max(0, min(requestTimeout, elapsed))
	index := elapsed.Round(10*time.Microsecond) / (10 * time.Microsecond)
	if elapsed >= time.Second {
		index = fineBuckets + (elapsed-time.Second).Round(time.Millisecond)/time.Millisecond
	}
	s.okCount++
	s.latencies[index]++
}

// percentile returns the nearest-rank latency in ms after workers have drained.
func (s *endpointStats) percentile(percent int64) float64 {
	if s.okCount == 0 {
		return 0
	}
	remaining := (s.okCount*percent + 99) / 100
	for i, n := range s.latencies {
		remaining -= n
		if remaining <= 0 {
			if i >= fineBuckets {
				return 1000 + float64(i-fineBuckets)
			}
			return float64(i) / 100
		}
	}
	return 0
}

type summaryRow struct {
	Failures map[string]failureWindow `json:"failures,omitempty"`
	Endpoint string                   `json:"endpoint"`
	Requests int64                    `json:"requests"`
	Errors   int64                    `json:"errors"`
	RPS      float64                  `json:"rps"`
	P50Ms    float64                  `json:"p50_ms"`
	P95Ms    float64                  `json:"p95_ms"`
	P99Ms    float64                  `json:"p99_ms"`
}

type soakSample struct {
	ElapsedSec     int     `json:"elapsed_sec"`
	Goroutines     int     `json:"goroutines"`
	HeapInuseMB    float64 `json:"heap_inuse_mb"`
	RSSMB          float64 `json:"rss_mb"`
	DBOpen         int     `json:"db_open"`
	DBInUse        int     `json:"db_in_use"`
	DBWaitCount    int64   `json:"db_wait_count"`
	QueueWaiting   int64   `json:"db_queue_waiting"`
	QueueWaitCount int64   `json:"db_queue_wait_count"`
	QueueWaitMs    float64 `json:"db_queue_wait_ms"`
}

func readRSSMB(pid int) float64 {
	if pid <= 0 {
		return 0
	}
	if data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid)); err == nil {
		for line := range strings.Lines(string(data)) {
			if rest, ok := strings.CutPrefix(line, "VmRSS:"); ok {
				fields := strings.Fields(rest)
				if len(fields) == 2 && fields[1] == "kB" {
					if kb, err := strconv.ParseUint(fields[0], 10, 64); err == nil {
						return float64(kb) / 1024
					}
				}
			}
		}
	}
	out, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return 0
	}
	kb, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil {
		return 0
	}
	return kb / 1024.0
}

func fetchMetrics(client *http.Client, baseURL string, pid, elapsed int, gc bool) (*soakSample, error) {
	u := baseURL + "/debug/metrics"
	if gc {
		u += "?gc=1"
	}
	resp, err := client.Get(u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("metrics returned HTTP %d", resp.StatusCode)
	}
	var metrics struct {
		Goroutines     *int     `json:"goroutines"`
		Heap           *float64 `json:"heap_inuse_mb"`
		Open           *int     `json:"db_open"`
		InUse          *int     `json:"db_in_use"`
		Wait           *int64   `json:"db_wait_count"`
		QueueWaiting   *int64   `json:"db_queue_waiting"`
		QueueWaitCount *int64   `json:"db_queue_wait_count"`
		QueueWaitMs    *float64 `json:"db_queue_wait_ms"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&metrics); err != nil {
		return nil, err
	}
	if metrics.Goroutines == nil || metrics.Heap == nil || metrics.Open == nil || metrics.InUse == nil || metrics.Wait == nil {
		return nil, fmt.Errorf("incomplete server metrics")
	}
	if *metrics.Goroutines < 1 || *metrics.Heap < 0 || *metrics.InUse < 0 || *metrics.InUse > *metrics.Open || *metrics.Wait < 0 {
		return nil, fmt.Errorf("inconsistent server metrics")
	}
	if metrics.QueueWaiting == nil || metrics.QueueWaitCount == nil || metrics.QueueWaitMs == nil {
		return nil, fmt.Errorf("incomplete database queue metrics")
	}
	if *metrics.QueueWaiting < 0 || *metrics.QueueWaitCount < *metrics.QueueWaiting || *metrics.QueueWaitMs < 0 {
		return nil, fmt.Errorf("inconsistent database queue metrics")
	}
	rss := readRSSMB(pid)
	if pid > 0 && rss <= 0 {
		return nil, fmt.Errorf("missing RSS for server PID %d", pid)
	}
	return &soakSample{
		ElapsedSec: elapsed, Goroutines: *metrics.Goroutines,
		HeapInuseMB: round2(*metrics.Heap), RSSMB: round2(rss),
		DBOpen: *metrics.Open, DBInUse: *metrics.InUse, DBWaitCount: *metrics.Wait,
		QueueWaiting: *metrics.QueueWaiting, QueueWaitCount: *metrics.QueueWaitCount, QueueWaitMs: *metrics.QueueWaitMs,
	}, nil
}

func main() {
	baseURL := flag.String("url", "http://127.0.0.1:18380", "target base URL")
	token := flag.String("token", "aula-stress-bearer-token-v1", "bearer token")
	concurrency := flag.Int("c", 128, "concurrent workers")
	ramp := flag.Duration("ramp", 0, "spread worker starts over this interval before the full-load duration")
	duration := flag.Duration("d", 15*time.Second, "test duration")
	sampleEvery := flag.Duration("sample", 0, "optional metrics sampling interval (e.g. 10s)")
	serverPID := flag.Int("pid", 0, "server PID for RSS sampling")
	outJSON := flag.String("out", "", "optional JSON output file")
	flag.Parse()
	if *concurrency < 1 || *duration <= 0 || *ramp < 0 || *sampleEvery < 0 || *duration+*ramp <= 0 {
		log.Fatal("invalid concurrency, duration, ramp or sampling interval")
	}

	transport := &http.Transport{
		MaxIdleConns:        *concurrency * 2,
		MaxIdleConnsPerHost: *concurrency * 2,
		MaxConnsPerHost:     *concurrency * 2,
		IdleConnTimeout:     30 * time.Second,
	}
	client := &http.Client{
		Transport:     transport,
		Timeout:       requestTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	stats := map[string]*endpointStats{
		"GET /api/admin/items":     {},
		"GET /api/admin/dashboard": {},
		"POST /api/admin/items":    {},
		"PUT /api/admin/items/:id": {},
	}
	authHeader := "Bearer " + *token
	postPayload := []byte(`{"name":"Stress Write Item","price":299,"status":"active"}`)
	putPayload := []byte(`{"price":399}`)

	ctx, cancel := context.WithTimeout(context.Background(), *duration+*ramp)
	defer cancel()

	var samples []soakSample
	var sampleErrors int
	var sampler sync.WaitGroup

	started := time.Now()
	if *sampleEvery > 0 {
		sampler.Go(func() {
			ticker := time.NewTicker(*sampleEvery)
			defer ticker.Stop()
			record := func() {
				sample, err := fetchMetrics(client, *baseURL, *serverPID, int(time.Since(started).Seconds()), false)
				if err != nil {
					sampleErrors++
					if sampleErrors == 1 {
						log.Printf("metrics unavailable: %v", err)
					}
					return
				}
				samples = append(samples, *sample)
			}
			record()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					record()
				}
			}
		})
	}

	var wg sync.WaitGroup
	for w := 0; w < *concurrency; w++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			if *ramp > 0 {
				time.Sleep(time.Duration(float64(*ramp) * float64(workerID) / float64(*concurrency)))
			}
			rng := rand.New(rand.NewPCG(uint64(workerID+1), uint64(time.Now().UnixNano())))
			// Stop scheduling at the deadline. Drain accepted requests under the client timeout.
			for ctx.Err() == nil {
				roll := rng.IntN(100)
				var (
					ep  string
					req *http.Request
					err error
				)
				switch {
				case roll < 70:
					ep = "GET /api/admin/items"
					page := rng.IntN(5) + 1
					req, err = http.NewRequest(http.MethodGet,
						fmt.Sprintf("%s/api/admin/items?page=%d&pageSize=20&status=active", *baseURL, page), nil)
				case roll < 90:
					ep = "GET /api/admin/dashboard"
					req, err = http.NewRequest(http.MethodGet, *baseURL+"/api/admin/dashboard", nil)
				case roll < 96:
					ep = "POST /api/admin/items"
					req, err = http.NewRequest(http.MethodPost, *baseURL+"/api/admin/items", bytes.NewReader(postPayload))
					if err == nil {
						req.Header.Set("Content-Type", "application/json")
					}
				default:
					ep = "PUT /api/admin/items/:id"
					id := rng.IntN(1000) + 1
					req, err = http.NewRequest(http.MethodPut,
						fmt.Sprintf("%s/api/admin/items/%d", *baseURL, id), bytes.NewReader(putPayload))
					if err == nil {
						req.Header.Set("Content-Type", "application/json")
					}
				}
				if err != nil {
					log.Fatal(err)
				}
				req.Header.Set("Authorization", authHeader)
				t0 := time.Now()
				resp, err := client.Do(req)
				if err != nil {
					stats[ep].record(time.Since(t0), failureReason(0, 0, 0, err), started)
					continue
				}
				n, readErr := io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
				want := http.StatusOK
				if req.Method == http.MethodPost {
					want = http.StatusCreated
				}
				stats[ep].record(time.Since(t0), failureReason(resp.StatusCode, want, n, readErr), started)
			}
		}(w)
	}
	wg.Wait()
	elapsedSec := time.Since(started).Seconds()
	sampler.Wait()
	client.CloseIdleConnections()

	var cooldown *soakSample
	if *sampleEvery > 0 {
		time.Sleep(5 * time.Second)
		var err error
		cooldown, err = fetchMetrics(client, *baseURL, *serverPID, int(time.Since(started).Seconds()), true)
		if err != nil {
			sampleErrors++
			log.Printf("cooldown unavailable: %v", err)
		}
	}

	keys := []string{
		"GET /api/admin/items",
		"GET /api/admin/dashboard",
		"POST /api/admin/items",
		"PUT /api/admin/items/:id",
	}
	var rows []summaryRow
	var totalReq, totalErr int64
	for _, k := range keys {
		st := stats[k]
		totalReq += st.okCount
		totalErr += st.errCount
		rows = append(rows, summaryRow{
			Endpoint: k,
			Failures: st.failures,
			Requests: st.okCount,
			Errors:   st.errCount,
			RPS:      round2(float64(st.okCount) / elapsedSec),
			P50Ms:    st.percentile(50),
			P95Ms:    st.percentile(95),
			P99Ms:    st.percentile(99),
		})
	}

	report := map[string]any{
		"concurrency":    *concurrency,
		"ramp_sec":       ramp.Seconds(),
		"duration_sec":   round2(elapsedSec),
		"total_req":      totalReq,
		"total_attempts": totalReq + totalErr,
		"total_err":      totalErr,
		"total_rps":      round2(float64(totalReq) / elapsedSec),
		"endpoints":      rows,
		"soak_samples":   samples,
		"sample_errors":  sampleErrors,
		"cooldown":       cooldown,
	}
	if *outJSON != "" {
		b, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(*outJSON, b, 0o644); err != nil {
			log.Fatal(err)
		}
	}
	fmt.Printf("Total: %d successful requests (%.1f RPS), %d errors in %.1fs (c=%d)\n", totalReq, float64(totalReq)/elapsedSec, totalErr, elapsedSec, *concurrency)
	for _, r := range rows {
		fmt.Printf("  %-26s | %8.1f RPS | P50 %5.2fms | P95 %5.2fms | P99 %5.2fms | err=%d\n",
			r.Endpoint, r.RPS, r.P50Ms, r.P95Ms, r.P99Ms, r.Errors)
	}
	if cooldown != nil {
		fmt.Printf("Cooldown (+5s GC): goroutines=%d heap_inuse=%.2fMB rss=%.2fMB db_open=%d db_in_use=%d db_queued=%d\n",
			cooldown.Goroutines, cooldown.HeapInuseMB, cooldown.RSSMB, cooldown.DBOpen, cooldown.DBInUse, cooldown.QueueWaiting)
	}
	if totalReq == 0 || totalErr != 0 || sampleErrors != 0 || (cooldown != nil && (cooldown.DBInUse != 0 || cooldown.QueueWaiting != 0)) {
		log.Fatal("load check failed: inspect requests, sample errors and database cooldown")
	}
}

func round2(v float64) float64 {
	return float64(int(v*100+0.5)) / 100.0
}
