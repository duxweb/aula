package aula

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/duxweb/aula/internal/sqlitedsn"
	"github.com/duxweb/runa/command"
	"github.com/duxweb/runa/runtime"
)

type schemaCommandKey struct{}

// WithCommandArgs tells Aula which command a native Runa Execute will run.
// Use app.Execute(aula.WithCommandArgs(ctx, args), args) when args differ from
// os.Args[1:], before freezing the app. Runa Run and Aula Execute do not need it.
func WithCommandArgs(ctx context.Context, args []string) context.Context {
	if ctx == nil {
		ctx = runtime.DefaultContext()
	}
	return context.WithValue(ctx, schemaCommandKey{}, schemaPreviewArgs(args))
}

type schemaCommandProbe struct {
	syncCommand
	preview bool
}

func (p *schemaCommandProbe) Run(_ context.Context, output *command.Context) error {
	p.preview = output.Get[bool]("plan")
	return nil
}

func schemaPreviewArgs(args []string) bool {
	// Runa's root command also accepts an explicit end-of-options marker.
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	if len(args) == 0 || args[0] != "db:sync" {
		return false
	}
	// Use the same flags and parser as the real command, without dispatching
	// it. Help and malformed commands must not trigger an applying bootstrap.
	p := &schemaCommandProbe{preview: true}
	commands := command.New()
	commands.Register(p)
	err := commands.Execute(context.Background(), nil, args, command.ExecuteConfig{Writer: io.Discard, ErrWriter: io.Discard})
	return err != nil || p.preview
}

// A missing database has an empty schema. Inspect a private memory database
// instead of creating the configured file or any of its parent directories.
// For existing files omit normal connection pragmas (including journal_mode).
func (registry *schemaRegistry) previewSQLiteDSN(root, dsn string) (string, error) {
	name, query, _ := strings.Cut(dsn, "?")
	if _, err := url.ParseQuery(query); err != nil {
		return "", err
	}
	if sqlitedsn.Memory(dsn) {
		return ":memory:", nil
	}
	if strings.HasPrefix(name, "file:") {
		u, err := url.Parse(name)
		if err != nil {
			return "", err
		}
		if u.Host != "" && u.Host != "localhost" {
			return "", fmt.Errorf("aula: SQLite requires a local file URI")
		}
		name = u.Path
		if u.Opaque != "" {
			name, err = url.PathUnescape(u.Opaque)
			if err != nil {
				return "", err
			}
		}
	}
	if name == "" {
		return "", fmt.Errorf("aula: SQLite filename is required")
	}
	if !filepath.IsAbs(name) {
		name = filepath.Join(root, name)
	}
	path, err := filepath.Abs(name)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return ":memory:", nil
	} else if err != nil {
		return "", err
	}
	path, err = filepath.EvalSymlinks(path) // SQLite journals belong to the real path.
	if err != nil {
		return "", err
	}
	// mode=ro alone can still create WAL/SHM files; immutable avoids that
	// but ignores a live WAL. Only inspect a quiescent main file, and reject
	// the result if the source changed during inspection.
	registry.checkSnapshot = func() error {
		current, err := os.Stat(path)
		if err != nil {
			return err
		}
		if !current.Mode().IsRegular() || !os.SameFile(info, current) || info.Size() != current.Size() || !info.ModTime().Equal(current.ModTime()) {
			return fmt.Errorf("aula: SQLite database changed during schema preview; use a stable SQLite backup")
		}
		for _, suffix := range []string{"-wal", "-journal"} {
			journal, err := os.Stat(path + suffix)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return err
			}
			if journal.Size() != 0 {
				return fmt.Errorf("aula: SQLite schema preview requires a checkpointed database without a pending WAL or journal; use a stable SQLite backup")
			}
		}
		return nil
	}
	if err := registry.checkSnapshot(); err != nil {
		return "", err
	}
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(path), RawQuery: "mode=ro&immutable=1"}).String(), nil
}
