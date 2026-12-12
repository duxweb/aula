package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type endpointStats struct {
	mu        sync.Mutex
	latencies []float64
	okCount   int64
	errCount  int64
}

func (s *endpointStats) record(ms float64, ok bool) {
	s.mu.Lock()
	if ok {
		s.okCount++
		s.latencies = append(s.latencies, ms)
	} else {
		s.errCount++
	}
	s.mu.Unlock()
}

type summaryRow struct {
	Endpoint string  `json:"endpoint"`
	Requests int64   `json:"requests"`
	Errors   int64   `json:"errors"`
	RPS      float64 `json:"rps"`
	P50Ms    float64 `json:"p50_ms"`
	P95Ms    float64 `json:"p95_ms"`
	P99Ms    float64 `json:"p99_ms"`
}

type soakSample struct {
	ElapsedSec  int     `json:"elapsed_sec"`
	Goroutines  int     `json:"goroutines"`
	HeapInuseMB float64 `json:"heap_inuse_mb"`
	RSSMB       float64 `json:"rss_mb"`
	DBOpen      int     `json:"db_open"`
	DBInUse     int     `json:"db_in_use"`
	DBWaitCount int64   `json:"db_wait_count"`
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(float64(len(sorted)-1) * p)
	return sorted[idx]
}

func readRSSMB(pid int) float64 {
	if pid <= 0 {
		return 0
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

func fetchMetrics(client *http.Client, baseURL string, gc bool) map[string]any {
	u := baseURL + "/debug/metrics"
	if gc {
		u += "?gc=1"
	}
	resp, err := client.Get(u)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	var m map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&m)
	return m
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
	if *concurrency < 1 || *duration <= 0 || *ramp < 0 {
		log.Fatal("invalid concurrency, duration or ramp")
	}

	transport := &http.Transport{
		MaxIdleConns:        *concurrency * 2,
		MaxIdleConnsPerHost: *concurrency * 2,
		MaxConnsPerHost:     *concurrency * 2,
		IdleConnTimeout:     30 * time.Second,
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   10 * time.Second,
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
	var sampler sync.WaitGroup

	started := time.Now()
	if *sampleEvery > 0 {
		sampler.Go(func() {
			ticker := time.NewTicker(*sampleEvery)
			defer ticker.Stop()
			record := func(elapsed int, gc bool) {
				m := fetchMetrics(client, *baseURL, gc)
				if m == nil {
					return
				}

				samples = append(samples, soakSample{
					ElapsedSec:  elapsed,
					Goroutines:  int(asFloat(m["goroutines"])),
					HeapInuseMB: round2(asFloat(m["heap_inuse_mb"])),
					RSSMB:       round2(readRSSMB(*serverPID)),
					DBOpen:      int(asFloat(m["db_open"])),
					DBInUse:     int(asFloat(m["db_in_use"])),
					DBWaitCount: int64(asFloat(m["db_wait_count"])),
				})

			}
			record(0, false)
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					record(int(time.Since(started).Seconds()), false)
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
				elapsedMs := float64(time.Since(t0).Microseconds()) / 1000.0
				if err != nil {

					stats[ep].record(elapsedMs, false)
					continue
				}
				_, readErr := io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
				stats[ep].record(float64(time.Since(t0).Microseconds())/1000, readErr == nil && resp.StatusCode >= 200 && resp.StatusCode < 300)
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
		if m := fetchMetrics(client, *baseURL, true); m != nil {
			c := soakSample{
				ElapsedSec:  int(elapsedSec) + 5,
				Goroutines:  int(asFloat(m["goroutines"])),
				HeapInuseMB: round2(asFloat(m["heap_inuse_mb"])),
				RSSMB:       round2(readRSSMB(*serverPID)),
				DBOpen:      int(asFloat(m["db_open"])),
				DBInUse:     int(asFloat(m["db_in_use"])),
				DBWaitCount: int64(asFloat(m["db_wait_count"])),
			}
			cooldown = &c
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
		slices.Sort(st.latencies)
		totalReq += st.okCount
		totalErr += st.errCount
		rows = append(rows, summaryRow{
			Endpoint: k,
			Requests: st.okCount,
			Errors:   st.errCount,
			RPS:      round2(float64(st.okCount) / elapsedSec),
			P50Ms:    round2(percentile(st.latencies, 0.50)),
			P95Ms:    round2(percentile(st.latencies, 0.95)),
			P99Ms:    round2(percentile(st.latencies, 0.99)),
		})
	}

	report := map[string]any{
		"concurrency":  *concurrency,
		"ramp_sec":     ramp.Seconds(),
		"duration_sec": round2(elapsedSec),
		"total_req":    totalReq,
		"total_err":    totalErr,
		"total_rps":    round2(float64(totalReq) / elapsedSec),
		"endpoints":    rows,
		"soak_samples": samples,
		"cooldown":     cooldown,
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
	fmt.Printf("Total: %d reqs (%.1f RPS), %d errors in %.1fs (c=%d)\n", totalReq, float64(totalReq)/elapsedSec, totalErr, elapsedSec, *concurrency)
	for _, r := range rows {
		fmt.Printf("  %-26s | %8.1f RPS | P50 %5.2fms | P95 %5.2fms | P99 %5.2fms | err=%d\n",
			r.Endpoint, r.RPS, r.P50Ms, r.P95Ms, r.P99Ms, r.Errors)
	}
	if cooldown != nil {
		fmt.Printf("Cooldown (+5s GC): goroutines=%d heap_inuse=%.2fMB rss=%.2fMB db_open=%d db_in_use=%d\n",
			cooldown.Goroutines, cooldown.HeapInuseMB, cooldown.RSSMB, cooldown.DBOpen, cooldown.DBInUse)
	}
}

func asFloat(v any) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return 0
}

func round2(v float64) float64 {
	return float64(int(v*100+0.5)) / 100.0
}
