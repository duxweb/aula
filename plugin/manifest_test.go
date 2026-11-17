package plugin

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestManifestRejectsUntrustedModifiedOrIncompatiblePackages(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "plugin")
	if err := os.WriteFile(binary, []byte("test binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	digest, err := FileDigest(binary)
	if err != nil {
		t.Fatal(err)
	}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	manifest := Manifest{Name: "sample", Version: "v0.1.0", MinAula: AulaVersion, Protocol: ProtocolVersion, OS: runtime.GOOS, Arch: runtime.GOARCH, Binary: "plugin", SHA256: digest}
	if err := manifest.Sign("test", private); err != nil {
		t.Fatal(err)
	}
	keys := map[string]ed25519.PublicKey{"test": public}
	if err := manifest.Verify(dir, keys, false); err != nil {
		t.Fatal(err)
	}
	if err := manifest.Verify(dir, nil, false); err == nil {
		t.Fatal("untrusted signature was accepted")
	}
	for _, change := range []func(*Manifest){
		func(m *Manifest) { m.Name = "../escape" },
		func(m *Manifest) { m.Version = "v9.0.0" },
		func(m *Manifest) { m.MinAula = "v99.0.0" },
		func(m *Manifest) { m.Binary = "../plugin" },
		func(m *Manifest) { m.SHA256 = "wrong" },
	} {
		altered := manifest
		change(&altered)
		if err := altered.Verify(dir, keys, false); err == nil {
			t.Fatal("modified manifest was accepted")
		}
	}
	if err := os.WriteFile(binary, []byte("modified"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := manifest.Verify(dir, keys, false); err == nil {
		t.Fatal("modified binary was accepted")
	}
}
