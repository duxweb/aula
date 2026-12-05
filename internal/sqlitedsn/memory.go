// Package sqlitedsn shares SQLite connection semantics between setup and runtime.
package sqlitedsn

import (
	"net/url"
	"slices"
	"strings"
)

// Memory reports whether the DSN selects a database backed only by memory.
func Memory(dsn string) bool {
	name, query, _ := strings.Cut(dsn, "?")
	if path, uri := strings.CutPrefix(name, "file:"); uri {
		name, _ = url.PathUnescape(path)
	}
	params, _ := url.ParseQuery(query)
	return name == ":memory:" || slices.Contains(params["mode"], "memory") || slices.Contains(params["vfs"], "memdb")
}
