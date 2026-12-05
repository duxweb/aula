package plugin

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestDelegationKeepsV1Compatibility(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "module")
	if err := os.WriteFile(file, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	digest, err := FileDigest(file)
	if err != nil {
		t.Fatal(err)
	}
	m := Manifest{Name: "sample", Version: "v0.1.0", MinAula: AulaVersion, Protocol: 1, OS: runtime.GOOS, Arch: runtime.GOARCH, Binary: "module", SHA256: digest}
	if err := m.Verify(dir, nil, true); err != nil {
		t.Fatal(err)
	}
	if Handshake.ProtocolVersion != 1 {
		t.Fatal("optional delegation capability changed the v1 handshake")
	}
}
