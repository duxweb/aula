package aula

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/duxweb/aula/setup"
)

func TestSQLiteRelativeURIUsesProjectRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "project with spaces")
	db, err := OpenDatabase(context.Background(), root, setup.DatabaseConfig{Driver: "sqlite", DSN: "file:storage/project.sqlite?cache=shared"})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(context.Background())
	if _, err := os.Stat(filepath.Join(root, "storage", "project.sqlite")); err != nil {
		t.Fatalf("database was not placed under the project root: %v", err)
	}
}

func TestSQLiteMemoryDSNDetection(t *testing.T) {
	for _, dsn := range []string{":memory:", "file::memory:", "file::memory:?cache=shared", "file:memdb1?mode=memory&cache=shared"} {
		if !isSQLiteMemoryDSN(dsn) {
			t.Fatalf("expected %q to be detected as in-memory SQLite DSN", dsn)
		}
	}
	if isSQLiteMemoryDSN("storage/project.sqlite") {
		t.Fatal("persistent SQLite path matched memory DSN")
	}
}
