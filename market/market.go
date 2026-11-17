// Package market loads the shared source-module and process-plugin index.
package market

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"
)

//go:embed index.json
var officialIndex []byte

type Download struct {
	OS   string `json:"os"`
	Arch string `json:"arch"`
	URL  string `json:"url"`
}

type Entry struct {
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	Path        string     `json:"path,omitempty"`
	Version     string     `json:"version"`
	Downloads   []Download `json:"downloads,omitempty"`
}

func (entry Entry) DownloadURL() string {
	for _, download := range entry.Downloads {
		if download.OS == runtime.GOOS && download.Arch == runtime.GOARCH {
			return download.URL
		}
	}
	return ""
}

func Load(ctx context.Context, location string) ([]Entry, error) {
	data := officialIndex
	var err error
	if strings.HasPrefix(location, "https://") || strings.HasPrefix(location, "http://") {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
		if err != nil {
			return nil, err
		}
		response, err := (&http.Client{Timeout: 20 * time.Second}).Do(request)
		if err != nil {
			return nil, err
		}
		defer response.Body.Close()
		if response.StatusCode != 200 {
			return nil, fmt.Errorf("aula market: HTTP %d", response.StatusCode)
		}
		data, err = io.ReadAll(io.LimitReader(response.Body, (4<<20)+1))
		if err != nil {
			return nil, err
		}
	} else if location != "" {
		data, err = os.ReadFile(location)
	}
	if err != nil {
		return nil, err
	}
	if len(data) > 4<<20 {
		return nil, errors.New("aula market: index exceeds 4 MiB")
	}
	var entries []Entry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, err
	}
	return entries, nil
}
