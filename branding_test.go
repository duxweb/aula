package aula

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
)

func TestBrandingCoalescesLoadsAndSharedInvalidationRefreshes(t *testing.T) {
	app := New().Frontend(FrontendConfig{})
	var reads atomic.Int64
	var title atomic.Value
	title.Store("Original")
	if err := Handle(app.Kit(), SettingsGet, func(context.Context, SettingValuesInput) (map[string]string, error) {
		reads.Add(1)
		return map[string]string{"site.title": title.Load().(string)}, nil
	}); err != nil {
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	for range 12 {
		workers.Go(func() { _ = app.frontendConfig(context.Background()); _ = app.branding(context.Background()) })
	}
	workers.Wait()
	if reads.Load() != 1 {
		t.Fatalf("branding queried %d times", reads.Load())
	}
	values := app.branding(context.Background())
	values["site.title"] = "Caller mutation"
	if app.branding(context.Background())["site.title"] != "Original" {
		t.Fatal("cached map was exposed")
	}
	title.Store("Updated")
	app.Kit().forModule("system").InvalidateBranding()
	if app.branding(context.Background())["site.title"] != "Updated" || reads.Load() != 2 {
		t.Fatal("module invalidation did not refresh shared branding")
	}
}

func TestBrandingReportsReadErrorsAndRetries(t *testing.T) {
	app := New().Frontend(FrontendConfig{})
	var log bytes.Buffer
	app.Kit().SetLogger(slog.New(slog.NewTextHandler(&log, nil)))
	reads := 0
	if err := Handle(app.Kit(), SettingsGet, func(context.Context, SettingValuesInput) (map[string]string, error) {
		reads++
		if reads == 1 {
			return nil, errors.New("settings unavailable")
		}
		return map[string]string{"site.title": "Recovered"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if app.branding(context.Background()) != nil {
		t.Fatal("failed branding read returned values")
	}
	if !bytes.Contains(log.Bytes(), []byte("Could not load admin branding")) {
		t.Fatal("branding error was swallowed")
	}
	if app.branding(context.Background())["site.title"] != "Recovered" {
		t.Fatal("failed load was cached")
	}
}

func TestBrandingInvalidationCannotKeepAnInflightOldLoad(t *testing.T) {
	app := New().Frontend(FrontendConfig{})
	started, release := make(chan struct{}), make(chan struct{})
	reads := 0
	if err := Handle(app.Kit(), SettingsGet, func(context.Context, SettingValuesInput) (map[string]string, error) {
		reads++
		if reads == 1 {
			close(started)
			<-release
			return map[string]string{"site.title": "Old"}, nil
		}
		return map[string]string{"site.title": "New"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	loaded := make(chan struct{})
	go func() { _ = app.branding(context.Background()); close(loaded) }()
	<-started
	invalidated := make(chan struct{})
	go func() { app.Kit().InvalidateBranding(); close(invalidated) }()
	close(release)
	<-loaded
	<-invalidated
	if app.branding(context.Background())["site.title"] != "New" {
		t.Fatal("old in-flight data survived invalidation")
	}
}
