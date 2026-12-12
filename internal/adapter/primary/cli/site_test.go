package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	runtimeadapter "github.com/canonical/sunbeam-watchtower/internal/adapter/primary/runtime"
)

func TestSiteGenerateLocal(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "team.yaml")
	out := filepath.Join(dir, "public")
	if err := os.WriteFile(cfg, []byte("site:\n  title: 'Ceph & OpenStack'\n  pages: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := NewRootCmd(&Options{AccessMode: runtimeadapter.AccessModeReadOnly})
	root.SetArgs([]string{"--config", cfg, "--server", "http://127.0.0.1:1", "site", "generate", "--output-dir", out})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	index, err := os.ReadFile(filepath.Join(out, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Ceph &amp; OpenStack", "No dashboards", `href="assets/site.css"`} {
		if !strings.Contains(string(index), want) {
			t.Errorf("missing %q in %s", want, index)
		}
	}
	if _, err := os.Stat(filepath.Join(out, "assets", "site.css")); err != nil {
		t.Fatal(err)
	}
}
