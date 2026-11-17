package aula

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"

	wire "github.com/duxweb/aula/plugin"
	"github.com/duxweb/runa/storage"
)

const pluginFileLimit = 20 << 20

func (manager *pluginManager) storageCall(ctx context.Context, input wire.StorageCall) (any, error) {
	disk, err := manager.app.kit.Storage().Of(input.Disk)
	if err != nil {
		return nil, err
	}
	options := []storage.FileOption{storage.ContentType(input.File.ContentType)}
	for key, value := range input.File.Meta {
		options = append(options, storage.FileMeta(key, value))
	}
	switch input.Operation {
	case "put":
		if len(input.Data) > pluginFileLimit {
			return nil, errors.New("aula: plugin storage files are limited to 20 MiB")
		}
		return nil, disk.Put(ctx, input.Path, bytes.NewReader(input.Data), options...)
	case "get":
		reader, info, err := disk.Get(ctx, input.Path)
		if err != nil {
			return nil, err
		}
		defer reader.Close()
		data, err := io.ReadAll(io.LimitReader(reader, pluginFileLimit+1))
		if err != nil {
			return nil, err
		}
		if len(data) > pluginFileLimit {
			return nil, errors.New("aula: plugin storage files are limited to 20 MiB")
		}
		return wire.StorageRead{Data: data, Info: info}, nil
	case "delete":
		return nil, disk.Delete(ctx, input.Paths...)
	case "exists":
		return disk.Exists(ctx, input.Path)
	case "info":
		return disk.Info(ctx, input.Path)
	case "list":
		list := []storage.ListOption{storage.Cursor(input.List.Cursor), storage.Limit(input.List.Limit)}
		if input.List.Recursive {
			list = append(list, storage.Recursive())
		}
		return disk.List(ctx, input.Path, list...)
	case "copy":
		return nil, disk.Copy(ctx, input.Path, input.To, options...)
	case "move":
		return nil, disk.Move(ctx, input.Path, input.To, options...)
	case "url":
		return disk.URL(ctx, input.Path)
	case "temp-url":
		return disk.TempURL(ctx, input.Path, input.TTL)
	case "sign-put":
		return disk.SignPut(ctx, input.Path, input.TTL, options...)
	case "sign-post":
		return disk.SignPost(ctx, input.Path, input.TTL, options...)
	default:
		return nil, errors.New("aula: unsupported storage operation")
	}
}

func (manager *pluginManager) cacheCall(ctx context.Context, input wire.CacheCall) (any, error) {
	pool, err := manager.app.kit.Cache().Of[json.RawMessage](input.Pool)
	if err != nil {
		return nil, err
	}
	switch input.Operation {
	case "get":
		value, found, err := pool.Get(ctx, input.Key)
		return wire.CacheRead{Value: value, Found: found}, err
	case "get-many":
		values, missing, err := pool.GetMany(ctx, input.Keys)
		return wire.CacheMany{Values: values, Missing: missing}, err
	case "set":
		return nil, pool.Set(ctx, input.Key, input.Value, input.TTL)
	case "set-many":
		return nil, pool.SetMany(ctx, input.Values, input.TTL)
	case "delete":
		return nil, pool.Delete(ctx, input.Keys...)
	case "has":
		return pool.Has(ctx, input.Key)
	case "purge":
		return nil, pool.Purge(ctx)
	case "stats":
		return pool.Stats(ctx), nil
	default:
		return nil, errors.New("aula: unsupported cache operation")
	}
}
