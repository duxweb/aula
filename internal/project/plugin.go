package project

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	wire "github.com/duxweb/aula/plugin"
	"golang.org/x/mod/semver"
)

type PluginBuildOptions struct {
	Directory string
	Output    string
	Version   string
	OS        string
	Arch      string
	Key       string
}

// GenerateSigningKey creates a private author key and a shareable trust-key file.
func GenerateSigningKey(name string) error {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.WriteString(file, base64.StdEncoding.EncodeToString(private)+"\n"); err != nil {
		file.Close()
		os.Remove(name)
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	hash := sha256.Sum256(public)
	data, err := json.MarshalIndent(map[string]string{hex.EncodeToString(hash[:8]): base64.StdEncoding.EncodeToString(public)}, "", "  ")
	if err != nil {
		return err
	}
	return WriteFile(name+".pub.json", append(data, '\n'), 0o644)
}

// BuildPlugin compiles the public Module type into a signed process package.
func (p *Project) BuildPlugin(ctx context.Context, options PluginBuildOptions) (string, error) {
	if !semver.IsValid(options.Version) {
		return "", errors.New("aula: plugin version must be a semantic version such as v0.1.0")
	}
	dir := options.Directory
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(p.Root, dir)
	}
	owner, err := open(dir, false)
	if err != nil {
		return "", err
	}
	importPath, err := owner.ModulePath()
	if err != nil {
		return "", err
	}
	relative, err := filepath.Rel(owner.Root, dir)
	if err != nil {
		return "", err
	}
	if relative != "." {
		importPath += "/" + filepath.ToSlash(relative)
	}
	temp, err := os.MkdirTemp(p.Root, ".aula-plugin-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(temp)
	entry := filepath.Join(temp, "main.go")
	probe := fmt.Sprintf("package main\nimport(\"encoding/json\";\"fmt\";\"os\"; module %q)\nfunc main(){m:=module.Module{};p,ok:=any(m).(interface{Pluggable()bool});if !ok||!p.Pluggable(){fmt.Fprintln(os.Stderr,\"aula: module does not declare Pluggable()\");os.Exit(1)};deps:=[]string{};if d,ok:=any(m).(interface{Depends()[]string});ok{deps=d.Depends()};json.NewEncoder(os.Stdout).Encode(map[string]any{\"name\":m.Name(),\"depends\":deps})}\n", importPath)
	if err := WriteFile(entry, []byte(probe), 0o644); err != nil {
		return "", err
	}
	result, err := p.Run(ctx, "go", "run", entry)
	if err != nil {
		return "", err
	}
	var info struct {
		Name    string
		Depends []string
	}
	if err := json.Unmarshal(result, &info); err != nil || !wire.NamePattern.MatchString(info.Name) {
		return "", errors.New("aula: plugin module returned an invalid name")
	}
	source := fmt.Sprintf("package main\nimport(module %q;\"github.com/duxweb/aula/pluginsdk\")\nfunc main(){pluginsdk.Serve(module.Module{})}\n", importPath)
	if err := WriteFile(entry, []byte(source), 0o644); err != nil {
		return "", err
	}
	if options.OS == "" {
		options.OS = runtime.GOOS
	}
	if options.Arch == "" {
		options.Arch = runtime.GOARCH
	}
	if options.Output == "" {
		options.Output = filepath.Join("dist", info.Name+"-"+options.OS+"-"+options.Arch)
	}
	target := options.Output
	if !filepath.IsAbs(target) {
		target = filepath.Join(p.Root, target)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		return "", errors.New("aula: plugin output already exists or cannot be inspected")
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", err
	}
	stageRoot, err := os.MkdirTemp(filepath.Dir(target), ".aula-package-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stageRoot)
	stage := filepath.Join(stageRoot, "package")
	if err := os.Mkdir(stage, 0o755); err != nil {
		return "", err
	}
	binary := "plugin"
	if options.OS == "windows" {
		binary += ".exe"
	}
	buildArgs := []string{"build", "-trimpath", "-o", filepath.Join(stage, binary), entry}
	var extraEnv []string
	if options.OS != runtime.GOOS || options.Arch != runtime.GOARCH {
		extraEnv = []string{"GOOS=" + options.OS, "GOARCH=" + options.Arch, "CGO_ENABLED=0"}
	}
	if len(extraEnv) > 0 && p.RunEnv != nil {
		if _, err := p.RunEnv(ctx, extraEnv, "go", buildArgs...); err != nil {
			return "", err
		}
	} else {
		if _, err := p.runEnv(ctx, extraEnv, "go", buildArgs...); err != nil {
			return "", err
		}
	}
	digest, err := wire.FileDigest(filepath.Join(stage, binary))
	if err != nil {
		return "", err
	}
	keyFile := options.Key
	if keyFile == "" {
		keyFile = filepath.Join(p.Root, ".aula", "signing.key")
		if _, err := os.Stat(keyFile); os.IsNotExist(err) {
			if err := GenerateSigningKey(keyFile); err != nil {
				return "", err
			}
		}
	}
	if !filepath.IsAbs(keyFile) {
		keyFile = filepath.Join(p.Root, keyFile)
	}
	encoded, err := os.ReadFile(keyFile)
	if err != nil {
		return "", err
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(encoded)))
	if err != nil || len(key) != ed25519.PrivateKeySize {
		return "", errors.New("aula: signing key must contain a base64 Ed25519 private key")
	}
	hash := sha256.Sum256(ed25519.PrivateKey(key).Public().(ed25519.PublicKey))
	manifest := wire.Manifest{Name: info.Name, Depends: info.Depends, Version: options.Version, MinAula: wire.AulaVersion, Protocol: wire.ProtocolVersion, OS: options.OS, Arch: options.Arch, Binary: binary, SHA256: digest}
	if err := manifest.Sign(hex.EncodeToString(hash[:8]), key); err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return "", err
	}
	if err := WriteFile(filepath.Join(stage, "plugin.yaml"), append(data, '\n'), 0o644); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", err
	}
	if err := os.Rename(stage, target); err != nil {
		return "", err
	}
	if err := ArchivePlugin(target, target+".tar.gz"); err != nil {
		return "", err
	}
	return target, nil
}

// ArchivePlugin writes a transport archive containing only regular package files.
func ArchivePlugin(dir, destination string) error {
	file, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	compressed := gzip.NewWriter(file)
	archive := tar.NewWriter(compressed)
	err = filepath.WalkDir(dir, func(name string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() {
			return walkErr
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return errors.New("aula: plugin packages cannot contain symbolic links or devices")
		}
		relative, err := filepath.Rel(dir, name)
		if err != nil {
			return err
		}
		if err := archive.WriteHeader(&tar.Header{Name: filepath.ToSlash(relative), Mode: int64(info.Mode().Perm()), Size: info.Size()}); err != nil {
			return err
		}
		source, err := os.Open(name)
		if err != nil {
			return err
		}
		_, err = io.Copy(archive, source)
		return errors.Join(err, source.Close())
	})
	result := errors.Join(err, archive.Close(), compressed.Close(), file.Close())
	if result != nil {
		os.Remove(destination)
	}
	return result
}
