package pluginsdk

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"time"

	wire "github.com/duxweb/aula/plugin"
	"github.com/duxweb/runa/cache"
	"github.com/duxweb/runa/storage"
)

type remoteStorage struct {
	host *wire.Client
	disk string
}

func (driver *remoteStorage) Name() string { return "host:" + driver.disk }
func (driver *remoteStorage) call(ctx context.Context, call wire.StorageCall, output any) error {
	call.Disk = driver.disk
	return driver.host.Invoke(ctx, "storage", call, output)
}
func (driver *remoteStorage) Put(ctx context.Context, path string, body io.Reader, options storage.FileOptions) error {
	data, err := io.ReadAll(io.LimitReader(body, (20<<20)+1))
	if err != nil {
		return err
	}
	if len(data) > 20<<20 {
		return errors.New("aula plugin: storage files are limited to 20 MiB")
	}
	return driver.call(ctx, wire.StorageCall{Operation: "put", Path: path, Data: data, File: options}, nil)
}
func (driver *remoteStorage) Get(ctx context.Context, path string) (io.ReadCloser, storage.FileInfo, error) {
	var result wire.StorageRead
	err := driver.call(ctx, wire.StorageCall{Operation: "get", Path: path}, &result)
	if err != nil {
		return nil, result.Info, err
	}
	return io.NopCloser(bytes.NewReader(result.Data)), result.Info, nil
}
func (driver *remoteStorage) Delete(ctx context.Context, paths ...string) error {
	return driver.call(ctx, wire.StorageCall{Operation: "delete", Paths: paths}, nil)
}
func (driver *remoteStorage) Exists(ctx context.Context, path string) (bool, error) {
	var result bool
	err := driver.call(ctx, wire.StorageCall{Operation: "exists", Path: path}, &result)
	return result, err
}
func (driver *remoteStorage) Info(ctx context.Context, path string) (storage.FileInfo, error) {
	var result storage.FileInfo
	err := driver.call(ctx, wire.StorageCall{Operation: "info", Path: path}, &result)
	return result, err
}
func (driver *remoteStorage) List(ctx context.Context, path string, options storage.ListOptions) (storage.FileList, error) {
	var result storage.FileList
	err := driver.call(ctx, wire.StorageCall{Operation: "list", Path: path, List: options}, &result)
	return result, err
}
func (driver *remoteStorage) Copy(ctx context.Context, from, to string, options storage.FileOptions) error {
	return driver.call(ctx, wire.StorageCall{Operation: "copy", Path: from, To: to, File: options}, nil)
}
func (driver *remoteStorage) Move(ctx context.Context, from, to string, options storage.FileOptions) error {
	return driver.call(ctx, wire.StorageCall{Operation: "move", Path: from, To: to, File: options}, nil)
}
func (driver *remoteStorage) URL(ctx context.Context, path string, _ storage.URLOptions) (string, error) {
	var result string
	err := driver.call(ctx, wire.StorageCall{Operation: "url", Path: path}, &result)
	return result, err
}
func (driver *remoteStorage) TempURL(ctx context.Context, path string, ttl time.Duration, _ storage.URLOptions) (string, error) {
	var result string
	err := driver.call(ctx, wire.StorageCall{Operation: "temp-url", Path: path, TTL: ttl}, &result)
	return result, err
}
func (driver *remoteStorage) SignPut(ctx context.Context, path string, ttl time.Duration, options storage.FileOptions) (storage.SignedURL, error) {
	var result storage.SignedURL
	err := driver.call(ctx, wire.StorageCall{Operation: "sign-put", Path: path, TTL: ttl, File: options}, &result)
	return result, err
}
func (driver *remoteStorage) SignPost(ctx context.Context, path string, ttl time.Duration, options storage.FileOptions) (storage.SignedPost, error) {
	var result storage.SignedPost
	err := driver.call(ctx, wire.StorageCall{Operation: "sign-post", Path: path, TTL: ttl, File: options}, &result)
	return result, err
}
func (*remoteStorage) Close(context.Context) error { return nil }

type remoteCache struct {
	host *wire.Client
	pool string
}

func (driver *remoteCache) Name() string { return "host:" + driver.pool }
func (driver *remoteCache) call(ctx context.Context, call wire.CacheCall, output any) error {
	call.Pool = driver.pool
	return driver.host.Invoke(ctx, "cache", call, output)
}
func (driver *remoteCache) Get(ctx context.Context, key string) ([]byte, bool, error) {
	var result wire.CacheRead
	err := driver.call(ctx, wire.CacheCall{Operation: "get", Key: key}, &result)
	return result.Value, result.Found, err
}
func (driver *remoteCache) GetMany(ctx context.Context, keys []string) (map[string][]byte, []string, error) {
	var result wire.CacheMany
	err := driver.call(ctx, wire.CacheCall{Operation: "get-many", Keys: keys}, &result)
	values := make(map[string][]byte, len(result.Values))
	for key, value := range result.Values {
		values[key] = value
	}
	return values, result.Missing, err
}
func (driver *remoteCache) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	return driver.call(ctx, wire.CacheCall{Operation: "set", Key: key, Value: value, TTL: ttl}, nil)
}
func (driver *remoteCache) SetMany(ctx context.Context, values map[string][]byte, ttl time.Duration) error {
	items := make(map[string]json.RawMessage, len(values))
	for key, value := range values {
		items[key] = value
	}
	return driver.call(ctx, wire.CacheCall{Operation: "set-many", Values: items, TTL: ttl}, nil)
}
func (driver *remoteCache) Has(ctx context.Context, key string) (bool, error) {
	var result bool
	err := driver.call(ctx, wire.CacheCall{Operation: "has", Key: key}, &result)
	return result, err
}
func (driver *remoteCache) Delete(ctx context.Context, keys ...string) error {
	return driver.call(ctx, wire.CacheCall{Operation: "delete", Keys: keys}, nil)
}
func (driver *remoteCache) Purge(ctx context.Context) error {
	return driver.call(ctx, wire.CacheCall{Operation: "purge"}, nil)
}
func (driver *remoteCache) Stats(ctx context.Context) cache.Stats {
	var result cache.Stats
	_ = driver.call(ctx, wire.CacheCall{Operation: "stats"}, &result)
	return result
}
func (*remoteCache) Close(context.Context) error { return nil }

type remoteLog struct {
	host  *wire.Client
	attrs map[string]any
	group string
}

func (*remoteLog) Enabled(context.Context, slog.Level) bool { return true }
func (handler *remoteLog) Handle(ctx context.Context, record slog.Record) error {
	attrs := make(map[string]any, len(handler.attrs)+record.NumAttrs())
	for key, value := range handler.attrs {
		attrs[key] = value
	}
	record.Attrs(func(attr slog.Attr) bool { attrs[handler.group+attr.Key] = attr.Value.Resolve().Any(); return true })
	return handler.host.Invoke(ctx, "log", wire.LogCall{Level: record.Level, Message: record.Message, Attrs: attrs}, nil)
}
func (handler *remoteLog) WithAttrs(values []slog.Attr) slog.Handler {
	clone := *handler
	clone.attrs = make(map[string]any, len(handler.attrs)+len(values))
	for key, value := range handler.attrs {
		clone.attrs[key] = value
	}
	for _, value := range values {
		clone.attrs[handler.group+value.Key] = value.Value.Resolve().Any()
	}
	return &clone
}
func (handler *remoteLog) WithGroup(name string) slog.Handler {
	clone := *handler
	if name != "" {
		clone.group += name + "."
	}
	return &clone
}
