package aula

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/duxweb/runa/core"
)

// FetchOptions controls a complete GET. Set a deadline on ctx for the entire operation.
type FetchOptions struct {
	Client   *http.Client
	Header   http.Header
	MaxBytes int64
	Attempts int
	Backoff  time.Duration
}

// FetchBytes uses the public HTTP client by default. Only transport errors,
// incomplete reads, HTTP 429 and server failures are eligible for a retry.
func FetchBytes(ctx context.Context, url string, options FetchOptions) ([]byte, string, error) {
	if options.MaxBytes <= 0 {
		return nil, "", errors.New("aula: positive download limit required")
	}
	client := options.Client
	if client == nil {
		client = SafeHTTPClient()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	if options.Header != nil {
		req.Header = options.Header.Clone()
	}
	delay := options.Backoff
	if delay <= 0 {
		delay = 500 * time.Millisecond
	}
	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
		wait := delay
		response, err := client.Do(req.Clone(ctx))
		if err == nil {
			status := response.StatusCode
			if status == http.StatusOK {
				data, readErr := core.ReadAllLimit(response.Body, options.MaxBytes)
				response.Body.Close()
				if readErr == nil {
					return data, response.Header.Get("Content-Type"), nil
				}
				if errors.Is(readErr, core.ErrTooLarge) {
					return nil, "", readErr
				}
				err = readErr
			} else {
				response.Body.Close()
				err = fmt.Errorf("download failed: HTTP %d", status)
				if status != http.StatusTooManyRequests && status < 500 {
					return nil, "", err
				}
				if raw := response.Header.Get("Retry-After"); raw != "" {
					if seconds, e := strconv.ParseUint(raw, 10, 32); e == nil {
						wait = max(wait, time.Duration(seconds)*time.Second)
					} else if date, e := http.ParseTime(raw); e == nil {
						wait = max(wait, time.Until(date))
					}
				}
			}
		}
		if attempt >= options.Attempts || wait > time.Minute {
			return nil, "", err
		}
		select {
		case <-ctx.Done():
			return nil, "", ctx.Err()
		case <-time.After(wait):
		}
		delay *= 2
	}
}
