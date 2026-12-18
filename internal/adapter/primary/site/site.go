// Package site renders selected Watchtower dashboards as static files.
package site

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	"html/template"
	"os"
	"regexp"
	"slices"

	"github.com/canonical/sunbeam-watchtower/internal/config"
)

// Dashboard binds a trusted HTML template to a lazy data source. Name is both
// the CLI selector and the directory under the site root.
type Dashboard struct {
	Name, Title string
	Template    string
	Load        func(context.Context) (any, error)
}

//go:embed layout.html watchtower.svg
var templates embed.FS

//go:embed site.css
var css string

var (
	layout     = template.Must(template.ParseFS(templates, "layout.html", "watchtower.svg"))
	stylesheet = []byte(cssHeader + css)
	slug       = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
)

type page struct {
	Site    string
	Current *Dashboard
	Links   []*Dashboard
	Data    any
}

func (p page) render() ([]byte, error) {
	// Each dashboard defines its own "content". Execute only clones so the
	// shared layout stays reusable and definitions cannot leak between pages.
	t, err := layout.Clone()
	if err != nil {
		return nil, err
	}
	// html/template needs "content" defined even for the index, where the
	// branch that calls it never runs.
	var content string
	if p.Current != nil {
		content = p.Current.Template
	}
	if _, err := t.New("content").Parse(content); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	buf.WriteString(htmlHeader)
	err = t.Execute(&buf, p)
	return buf.Bytes(), err
}

// Generate replaces only selected dashboards and shared files. No names means
// all enabled dashboards; the index also links to previously generated pages.
func Generate(ctx context.Context, dir string, cfg config.SiteConfig, names []string, dashboards ...Dashboard) error {
	enabled, err := resolve(dashboards, cfg.Pages, names)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()

	if cfg.Title == "" {
		cfg.Title = "Watchtower"
	}
	index := page{Site: cfg.Title, Links: make([]*Dashboard, 0, len(enabled))}
	files := make([]output, 0, len(enabled)+2)
	files = append(files, output{cssPath, stylesheet})
	for _, d := range enabled {
		path := d.Name + "/index.html"
		if len(names) == 0 || slices.Contains(names, d.Name) {
			data, err := d.Load(ctx)
			if err != nil {
				return fmt.Errorf("load %s: %w", d.Name, err)
			}
			body, err := (page{Site: cfg.Title, Current: d, Data: data}).render()
			if err != nil {
				return fmt.Errorf("render %s: %w", d.Name, err)
			}
			files = append(files, output{path, body})
		} else {
			state, err := inspectOutput(root, path)
			if err != nil {
				return err
			}
			if state != generated {
				continue
			}
		}
		index.Links = append(index.Links, d)
	}
	body, err := index.render()
	if err != nil {
		return fmt.Errorf("render index: %w", err)
	}
	// Publish the index last so it never advertises a page before it exists.
	return publish(root, append(files, output{"index.html", body}))
}

// Resolve both lists before calling any loader. Navigation follows the
// configured order, not the order of arguments on a particular run.
func resolve(dashboards []Dashboard, enabled, names []string) ([]*Dashboard, error) {
	byName := make(map[string]*Dashboard, len(dashboards))
	// Omitted site.pages tracks the registry; an explicit [] disables it all.
	all := enabled == nil
	for i := range dashboards {
		d := &dashboards[i]
		if !slug.MatchString(d.Name) || d.Name == "assets" || byName[d.Name] != nil {
			return nil, fmt.Errorf("invalid or duplicate dashboard name %q", d.Name)
		}
		byName[d.Name] = d
		if all {
			enabled = append(enabled, d.Name)
		}
	}
	pages := make([]*Dashboard, 0, len(enabled))
	for _, name := range enabled {
		if byName[name] == nil {
			return nil, fmt.Errorf("site.pages: unknown or duplicate dashboard %q", name)
		}
		pages = append(pages, byName[name])
		delete(byName, name)
	}
	for i, name := range names {
		if !slices.Contains(enabled, name) {
			return nil, fmt.Errorf("unknown or disabled dashboard %q", name)
		}
		if slices.Contains(names[:i], name) {
			return nil, fmt.Errorf("duplicate dashboard %q", name)
		}
	}
	return pages, nil
}
