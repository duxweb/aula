package plugin

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Extract unpacks a bounded transport archive without links or path traversal.
func Extract(reader io.Reader, dir string, maxBytes int64) error {
	compressed, err := gzip.NewReader(reader)
	if err != nil {
		return err
	}
	defer compressed.Close()
	// Bound total decompressed bytes: payload budget plus bounded tar headers/padding (<= 1024 entries) and trailing block slack.
	maxDecompressed := maxBytes + 1024*1024 + 16384
	limited := &io.LimitedReader{R: compressed, N: maxDecompressed + 1}
	archive := tar.NewReader(limited)
	var total int64
	for files := 0; ; files++ {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			maxTrailing := maxBytes
			if maxTrailing < 10240 {
				maxTrailing = 10240
			}
			trailing, copyErr := io.CopyN(io.Discard, limited, maxTrailing+1)
			if copyErr != nil && !errors.Is(copyErr, io.EOF) {
				return copyErr
			}
			if trailing > maxTrailing || limited.N == 0 {
				return errors.New("aula plugin: unpacked package is too large")
			}
			return nil
		}
		if err != nil {
			if limited.N == 0 {
				return errors.New("aula plugin: unpacked package is too large")
			}
			return err
		}
		if files >= 1024 || !fs.ValidPath(strings.TrimSuffix(header.Name, "/")) || strings.ContainsAny(header.Name, "\\:") {
			return errors.New("aula plugin: invalid archive path or too many entries")
		}
		name := filepath.Join(dir, filepath.FromSlash(header.Name))
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(name, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if header.Size < 0 || header.Size > maxBytes-total {
				return errors.New("aula plugin: unpacked package is too large")
			}
			total += header.Size
			if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
				return err
			}
			file, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fs.FileMode(header.Mode)&0o755|0o600)
			if err != nil {
				return err
			}
			_, copyErr := io.CopyN(file, archive, header.Size)
			if err := errors.Join(copyErr, file.Close()); err != nil {
				return err
			}
		default:
			return errors.New("aula plugin: package entries must be regular files or directories")
		}
	}
}
