package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLatencyHistogram(t *testing.T) {
	var stats endpointStats
	stats.record(time.Millisecond, "transport", time.Now())
	if stats.percentile(95) != 0 || stats.errCount != 1 {
		t.Fatal("failed samples must not affect latency")
	}
	var wg sync.WaitGroup
	for i := range 100 {
		wg.Go(func() { stats.record(time.Duration(i+1)*time.Millisecond, "", time.Now()) })
	}
	wg.Wait()
	if stats.okCount != 100 || stats.percentile(50) != 50 || stats.percentile(95) != 95 || stats.percentile(99) != 99 {
		t.Fatal("unexpected percentiles")
	}
	for _, test := range []struct {
		d  time.Duration
		ms float64
	}{
		{124 * time.Microsecond, 0.12}, {time.Second - time.Microsecond, 1000}, {time.Second, 1000}, {time.Millisecond * 1001, 1001}, {requestTimeout + time.Millisecond, 10000},
	} {
		var sample endpointStats
		sample.record(test.d, "", time.Now())
		if got := sample.percentile(99); got != test.ms {
			t.Errorf("%s: got %v ms, want %v", test.d, got, test.ms)
		}
	}
}

func TestMetricsRejectMissingMeasurements(t *testing.T) {
	const full = `{"goroutines":8,"heap_inuse_mb":1.25,"db_open":2,"db_in_use":0,"db_wait_count":5,"db_queue_waiting":0,"db_queue_wait_count":6,"db_queue_wait_ms":12.5}`
	for _, tc := range []struct {
		status int
		body   string
		valid  bool
	}{
		{200, full, true},
		{200, strings.Replace(full, `"db_queue_waiting":0`, `"db_queue_waiting":7`, 1), false},
		{200, strings.Replace(full, `"db_queue_wait_ms":12.5`, `"db_queue_wait_ms":-1`, 1), false},
		{200, strings.Replace(full, `"db_queue_wait_count":6`, `"db_queue_wait_count":null`, 1), false},
		{200, `{"goroutines":8,"heap_inuse_mb":1.25,"db_open":2,"db_in_use":3,"db_wait_count":5}`, false}, {200, `{"db_in_use":0}`, false}, {200, `null`, false}, {200, "truncated", false}, {503, full, false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("gc") != "1" {
				t.Error("missing cooldown flag")
			}
			w.WriteHeader(tc.status)
			fmt.Fprint(w, tc.body)
		}))
		sample, err := fetchMetrics(srv.Client(), srv.URL, 0, 15, true)
		srv.Close()
		if (err == nil) != tc.valid {
			t.Fatalf("status %d, body %q: %v", tc.status, tc.body, err)
		}
		if tc.valid && (sample.DBInUse != 0 || sample.DBWaitCount != 5 || sample.ElapsedSec != 15 || sample.QueueWaiting != 0 || sample.QueueWaitCount != 6 || sample.QueueWaitMs != 12.5) {
			t.Fatalf("unexpected metrics: %+v", sample)
		}
	}
}

func TestFailureDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		status int
		n      int64
		err    error
		want   string
	}{
		{0, 0, fmt.Errorf("wrapped: %w", context.DeadlineExceeded), "timeout"},
		{0, 0, errors.New("connection failed"), "transport"},
		{200, 15, io.ErrUnexpectedEOF, "body_read"},
		{200, 0, nil, "empty_body"},
		{503, 12, nil, "http_503"},
		{200, 1, nil, ""},
	} {
		if got := failureReason(tc.status, 200, tc.n, tc.err); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
	var stats endpointStats
	start := time.Now().Add(-2 * time.Second)
	stats.record(requestTimeout, "timeout", start)
	stats.record(time.Millisecond, "timeout", start)
	w := stats.failures["timeout"]
	if w.FirstSec < 2 || w.LastSec < w.FirstSec || w.Count != 2 || w.MaxMs != 10000 || stats.errCount != 2 || stats.okCount != 0 {
		t.Fatalf("bad window: %+v", w)
	}
}
