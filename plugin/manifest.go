// Package plugin defines the signed Aula process-plugin format and wire protocol.
package plugin

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"

	"golang.org/x/mod/semver"
)

const ProtocolVersion = 1
const AulaVersion = "v0.1.0"

var NamePattern = regexp.MustCompile("^[a-z][a-z0-9_]*$")

// Manifest is JSON-compatible YAML, signed over its canonical JSON without Signature.
type Manifest struct {
	Name      string   `json:"name"`
	Depends   []string `json:"depends,omitempty"`
	Version   string   `json:"version"`
	MinAula   string   `json:"min_aula"`
	MaxAula   string   `json:"max_aula,omitempty"`
	Protocol  int      `json:"protocol"`
	OS        string   `json:"os"`
	Arch      string   `json:"arch"`
	Binary    string   `json:"binary"`
	SHA256    string   `json:"sha256"`
	KeyID     string   `json:"key_id,omitempty"`
	Signature string   `json:"signature,omitempty"`
}

func ReadManifest(dir string) (Manifest, error) {
	data, err := os.ReadFile(filepath.Join(dir, "plugin.yaml"))
	if err != nil {
		return Manifest{}, err
	}
	var manifest Manifest
	if len(data) > 1<<20 {
		return manifest, errors.New("aula plugin: manifest exceeds 1 MiB")
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return manifest, err
	}
	return manifest, nil
}

func (manifest Manifest) payload() ([]byte, error) {
	manifest.Signature = ""
	return json.Marshal(manifest)
}

func (manifest *Manifest) Sign(keyID string, key ed25519.PrivateKey) error {
	if len(key) != ed25519.PrivateKeySize || keyID == "" {
		return errors.New("aula plugin: a signing key and key identifier are required")
	}
	manifest.KeyID = keyID
	data, err := manifest.payload()
	if err != nil {
		return err
	}
	manifest.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(key, data))
	return nil
}

// Verify checks platform, compatibility, binary digest, and the configured trust root.
func (manifest Manifest) Verify(dir string, keys map[string]ed25519.PublicKey, allowUnsigned bool) error {
	seen := map[string]bool{}
	for _, name := range manifest.Depends {
		if !NamePattern.MatchString(name) || name == manifest.Name || seen[name] {
			return errors.New("aula plugin: invalid module dependency")
		}
		seen[name] = true
	}
	if !NamePattern.MatchString(manifest.Name) || !semver.IsValid(manifest.Version) || manifest.Protocol != ProtocolVersion {
		return errors.New("aula plugin: invalid name, version, or protocol")
	}
	if manifest.OS != runtime.GOOS || manifest.Arch != runtime.GOARCH {
		return fmt.Errorf("aula plugin: requires %s/%s, host is %s/%s", manifest.OS, manifest.Arch, runtime.GOOS, runtime.GOARCH)
	}
	if !semver.IsValid(manifest.MinAula) || semver.Compare(AulaVersion, manifest.MinAula) < 0 || manifest.MaxAula != "" && (!semver.IsValid(manifest.MaxAula) || semver.Compare(AulaVersion, manifest.MaxAula) >= 0) {
		return errors.New("aula plugin: incompatible Aula version")
	}
	if manifest.Binary == "" || filepath.Base(manifest.Binary) != manifest.Binary || manifest.Binary == "." {
		return errors.New("aula plugin: binary must be a filename inside the plugin directory")
	}
	info, err := os.Lstat(filepath.Join(dir, manifest.Binary))
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("aula plugin: binary must be a regular file")
	}
	digest, err := FileDigest(filepath.Join(dir, manifest.Binary))
	if err != nil {
		return err
	}
	if digest != manifest.SHA256 {
		return errors.New("aula plugin: binary checksum mismatch")
	}
	if manifest.Signature == "" && allowUnsigned {
		return nil
	}
	key := keys[manifest.KeyID]
	signature, err := base64.StdEncoding.DecodeString(manifest.Signature)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return errors.New("aula plugin: missing or untrusted signature")
	}
	data, err := manifest.payload()
	if err != nil || !ed25519.Verify(key, data, signature) {
		return errors.New("aula plugin: invalid signature")
	}
	return nil
}

func FileDigest(name string) (string, error) {
	file, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
