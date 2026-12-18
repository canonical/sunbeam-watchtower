package site

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/canonical/sunbeam-watchtower/internal/config"
)

func read(t *testing.T, dir, name string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func TestIncrementalSite(t *testing.T) {
	dir := t.TempDir()
	var loaded []string
	var dashboards []Dashboard
	for _, name := range []string{"releases", "vanguard", "ci-health"} {
		dashboards = append(dashboards, Dashboard{Name: name, Title: name, Template: `<p>{{.}}</p>`, Load: func(context.Context) (any, error) {
			loaded = append(loaded, name)
			return "<" + name + ">", nil
		}})
	}
	generate := func(enabled, names, want []string) string {
		t.Helper()
		loaded = nil
		if err := Generate(t.Context(), dir, config.SiteConfig{Pages: enabled}, names, dashboards...); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(loaded, want) {
			t.Fatalf("loaded %v, want %v", loaded, want)
		}
		return read(t, dir, "index.html")
	}
	one := []string{"releases"}
	index := generate(nil, one, one)
	if !strings.Contains(index, `href="releases/index.html"`) || strings.Contains(index, "vanguard") {
		t.Fatal(index)
	}
	first := read(t, dir, "releases/index.html")
	for _, want := range []string{`href="../index.html"`, `href="../assets/site.css"`, `<p>&lt;releases&gt;</p>`} {
		if !strings.Contains(first, want) {
			t.Fatalf("missing %q in %s", want, first)
		}
	}
	pair := []string{"vanguard", "ci-health"}
	index = generate(nil, pair, pair)
	if read(t, dir, "releases/index.html") != first {
		t.Fatal("unselected dashboard was changed")
	}
	for _, name := range []string{"releases", "vanguard", "ci-health"} {
		if !strings.Contains(index, `href="`+name+`/index.html"`) {
			t.Fatalf("missing link to %s: %s", name, index)
		}
	}
	enabled := []string{"ci-health", "releases"}
	index = generate(enabled, nil, enabled)
	if strings.Contains(index, "vanguard") || !strings.Contains(index, "ci-health/") || strings.Index(index, "ci-health/") > strings.Index(index, "releases/") {
		t.Fatal(index)
	}
	if index = generate([]string{}, nil, nil); strings.Contains(index, "releases/") {
		t.Fatal(index)
	}
	generate(nil, nil, []string{"releases", "vanguard", "ci-health"})
}

func TestInvalidSelectionBeforeGeneration(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "public")
	dashboard := Dashboard{Name: "a", Load: func(context.Context) (any, error) {
		t.Fatal("started loading data for an invalid request")
		return nil, nil
	}}
	for _, tc := range []struct{ enabled, names []string }{
		{nil, []string{"a", "../unknown"}}, {nil, []string{"a", "a"}}, {[]string{}, []string{"a"}},
		{[]string{"unknown"}, nil}, {[]string{"a", "a"}, nil},
	} {
		if err := Generate(t.Context(), dir, config.SiteConfig{Pages: tc.enabled}, tc.names, dashboard); err == nil {
			t.Fatalf("accepted %+v", tc)
		}
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid selection created output: %v", err)
	}
}

func TestFailedRunPreservesSite(t *testing.T) {
	dir := t.TempDir()
	good := Dashboard{Name: "a", Template: "original", Load: func(context.Context) (any, error) { return nil, nil }}
	if err := Generate(t.Context(), dir, config.SiteConfig{}, nil, good); err != nil {
		t.Fatal(err)
	}
	index := read(t, dir, "index.html")
	good.Template = "replacement"
	for _, bad := range []Dashboard{
		{Name: "b", Load: func(context.Context) (any, error) { return nil, errors.New("offline") }},
		{Name: "b", Template: "{{", Load: good.Load},
	} {
		if err := Generate(t.Context(), dir, config.SiteConfig{Title: "replacement"}, nil, good, bad); err == nil {
			t.Fatal("expected generation error")
		}
		if read(t, dir, "index.html") != index || !strings.Contains(read(t, dir, "a/index.html"), "original") {
			t.Fatal("failed run replaced published files")
		}
	}
}

func TestInspectionFailurePreservesSite(t *testing.T) {
	dir := t.TempDir()
	a := Dashboard{Name: "a", Template: "original", Load: func(context.Context) (any, error) { return nil, nil }}
	b := Dashboard{Name: "b", Template: "other", Load: a.Load}
	if err := Generate(t.Context(), dir, config.SiteConfig{}, nil, a, b); err != nil {
		t.Fatal(err)
	}
	index := read(t, dir, "index.html")
	page := read(t, dir, "a/index.html")
	a.Template = "replacement"

	// Block lookup of b/index.html even when running with elevated privileges.
	if err := os.Rename(filepath.Join(dir, "b"), filepath.Join(dir, "saved-b")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, names := range [][]string{{"a"}, nil} {
		err := Generate(t.Context(), dir, config.SiteConfig{}, names, a, b)
		var pathErr *os.PathError
		if !errors.As(err, &pathErr) || pathErr.Path != "b/index.html" {
			t.Fatalf("Generate(%v) error = %v, want inspection error for b/index.html", names, err)
		}
		if read(t, dir, "index.html") != index || read(t, dir, "a/index.html") != page {
			t.Fatalf("Generate(%v) replaced published files after inspection failed", names)
		}
	}
}

func TestDashboardCannotOverwriteSiblingThroughLink(t *testing.T) {
	dir := t.TempDir()
	a := Dashboard{Name: "a", Template: "first", Load: func(context.Context) (any, error) { return nil, nil }}
	b := Dashboard{Name: "b", Template: "second", Load: a.Load}
	if err := Generate(t.Context(), dir, config.SiteConfig{}, []string{"a"}, a, b); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("a", filepath.Join(dir, "b")); err != nil {
		t.Fatal(err)
	}
	if err := Generate(t.Context(), dir, config.SiteConfig{}, []string{"b"}, a, b); err == nil || !strings.Contains(read(t, dir, "a/index.html"), "first") {
		t.Fatal("followed a link into an unselected dashboard")
	}
}

func TestPreserveUnmanagedOutput(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("existing site"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Generate(t.Context(), dir, config.SiteConfig{}, nil); err == nil || read(t, dir, "index.html") != "existing site" {
		t.Fatal("overwrote an unrelated index")
	}
}
