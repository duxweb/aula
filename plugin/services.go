package plugin

import (
	"encoding/json"
	"log/slog"
	"time"

	"github.com/duxweb/runa/storage"
)

// StorageCall describes a disk operation; the host resolves disk configuration.
type StorageCall struct {
	Disk      string
	Operation string
	Path      string
	Paths     []string
	To        string
	Data      []byte
	TTL       time.Duration
	File      storage.FileOptions
	List      storage.ListOptions
}

type StorageRead struct {
	Data []byte
	Info storage.FileInfo
}

type CacheCall struct {
	Pool      string
	Operation string
	Key       string
	Keys      []string
	Value     json.RawMessage
	Values    map[string]json.RawMessage
	TTL       time.Duration
}

type CacheRead struct {
	Value json.RawMessage
	Found bool
}

type CacheMany struct {
	Values  map[string]json.RawMessage
	Missing []string
}

type LogCall struct {
	Level   slog.Level
	Message string
	Attrs   map[string]any
}
