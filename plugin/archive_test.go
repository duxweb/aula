package plugin

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

func packageBytes(t *testing.T, header *tar.Header, data []byte) []byte {
	t.Helper()
	var output bytes.Buffer
	compressed := gzip.NewWriter(&output)
	archive := tar.NewWriter(compressed)
	if err := archive.WriteHeader(header); err != nil {
		t.Fatal(err)
	}
	if _, err := archive.Write(data); err != nil {
		t.Fatal(err)
	}
	archive.Close()
	compressed.Close()
	return output.Bytes()
}
func TestExtractRejectsTraversalLinksOversizeAndCorruptArchives(t *testing.T) {
	for _, test := range []struct {
		name   string
		header tar.Header
		limit  int64
	}{
		{"parent", tar.Header{Name: "../outside", Mode: 0600, Size: 4}, 1024},
		{"absolute", tar.Header{Name: "/outside", Mode: 0600, Size: 4}, 1024},
		{"backslash", tar.Header{Name: "..\\outside", Mode: 0600, Size: 4}, 1024},
		{"symlink", tar.Header{Name: "link", Linkname: "outside", Typeflag: tar.TypeSymlink}, 1024},
		{"oversize", tar.Header{Name: "binary", Mode: 0700, Size: 4}, 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			data := []byte("test")
			if test.header.Size == 0 {
				data = nil
			}
			if err := Extract(bytes.NewReader(packageBytes(t, &test.header, data)), t.TempDir(), test.limit); err == nil {
				t.Fatal("unsafe archive accepted")
			}
		})
	}
	data := packageBytes(t, &tar.Header{Name: "binary", Mode: 0700, Size: 4}, []byte("test"))
	root := t.TempDir()
	if err := Extract(bytes.NewReader(data), root, 1024); err != nil {
		t.Fatal(err)
	}
	if value, err := os.ReadFile(filepath.Join(root, "binary")); err != nil || string(value) != "test" {
		t.Fatal("archive contents changed")
	}
	data[len(data)-5] ^= 0xff
	if err := Extract(bytes.NewReader(data), t.TempDir(), 1024); err == nil {
		t.Fatal("corrupt archive accepted")
	}

	var bomb bytes.Buffer
	gz := gzip.NewWriter(&bomb)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: "a", Mode: 0o600, Size: 1})
	_, _ = tw.Write([]byte("x"))
	_ = tw.Close()
	_, _ = gz.Write(bytes.Repeat([]byte{0}, 32<<10))
	_ = gz.Close()
	if err := Extract(bytes.NewReader(bomb.Bytes()), t.TempDir(), 1024); err == nil {
		t.Fatal("gzip bomb with trailing zeros was accepted")
	}
}
