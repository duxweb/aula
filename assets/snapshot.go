package assets

import (
	"bytes"
	"io/fs"
	"path"
	"sort"
	"strings"
	"time"
)

// Snapshot stores immutable assets received from a process plugin.
type Snapshot map[string][]byte

func (snapshot Snapshot) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, fs.ErrInvalid
	}
	data, exists := snapshot[name]
	if !exists {
		return nil, fs.ErrNotExist
	}
	return &snapshotFile{Reader: bytes.NewReader(data), name: path.Base(name), size: int64(len(data))}, nil
}

func (snapshot Snapshot) ReadDir(name string) ([]fs.DirEntry, error) {
	if !fs.ValidPath(name) {
		return nil, fs.ErrInvalid
	}
	prefix := name + "/"
	if name == "." {
		prefix = ""
	}
	entries := make(map[string]fs.DirEntry)
	for filename, data := range snapshot {
		if !strings.HasPrefix(filename, prefix) {
			continue
		}
		child, _, directory := strings.Cut(strings.TrimPrefix(filename, prefix), "/")
		mode := fs.FileMode(0o444)
		if directory {
			mode |= fs.ModeDir
		}
		entries[child] = fs.FileInfoToDirEntry(snapshotInfo{name: child, size: int64(len(data)), mode: mode})
	}
	if len(entries) == 0 {
		return nil, fs.ErrNotExist
	}
	result := make([]fs.DirEntry, 0, len(entries))
	for _, entry := range entries {
		result = append(result, entry)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name() < result[j].Name() })
	return result, nil
}

type snapshotInfo struct {
	name string
	size int64
	mode fs.FileMode
}

func (info snapshotInfo) Name() string       { return info.name }
func (info snapshotInfo) Size() int64        { return info.size }
func (info snapshotInfo) Mode() fs.FileMode  { return info.mode }
func (info snapshotInfo) ModTime() time.Time { return time.Time{} }
func (info snapshotInfo) IsDir() bool        { return info.mode.IsDir() }
func (info snapshotInfo) Sys() any           { return nil }

type snapshotFile struct {
	*bytes.Reader
	name string
	size int64
}

func (file *snapshotFile) Close() error { return nil }
func (file *snapshotFile) Stat() (fs.FileInfo, error) {
	return snapshotInfo{name: file.name, size: file.size, mode: 0o444}, nil
}
