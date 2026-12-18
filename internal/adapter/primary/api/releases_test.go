// SPDX-FileCopyrightText: 2026 - gboutry
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/canonical/sunbeam-watchtower/internal/config"
	"github.com/canonical/sunbeam-watchtower/pkg/client"
	dto "github.com/canonical/sunbeam-watchtower/pkg/dto/v1"
)

func TestReleasesListAndShowEndpoints(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	application := newEphemeralTestApp(t, &config.Config{})
	cache, err := application.ReleaseCache()
	if err != nil {
		t.Fatalf("ReleaseCache() error = %v", err)
	}
	defer application.Close()
	if err := cache.Store(context.Background(), releaseFixture("sunbeam", "snap-openstack", "2024.1")); err != nil {
		t.Fatalf("Store() error = %v", err)
	}

	srv, base := startTestServer(t)
	defer srv.Shutdown(context.Background())
	RegisterReleasesAPI(srv.API(), application)

	resp, err := http.Get(base + "/api/v1/releases?track=2024.1&branch=risc-v")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	var list struct {
		Releases []map[string]any `json:"releases"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	if len(list.Releases) != 1 {
		t.Fatalf("releases = %+v, want one row", list.Releases)
	}
	if _, ok := list.Releases[0]["released_at"]; !ok {
		t.Fatalf("releases = %+v, want released_at field", list.Releases)
	}

	resp2, err := http.Get(base + "/api/v1/releases/snap-openstack")
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp2.StatusCode)
	}
}

func TestReleasesListReturnsAllRequestedProjects(t *testing.T) {
	// Cache one release per project. Gamma should never appear in the result.
	c := newReleaseTestClient(t,
		releaseFixture("alpha", "snap-a", "latest"),
		releaseFixture("beta", "snap-b", "latest"),
		releaseFixture("gamma", "snap-c", "latest"),
	)

	// Equivalent to: watchtower releases list --project alpha --project beta
	releases, err := c.ReleasesList(t.Context(), client.ReleasesListOptions{
		Projects: []string{"alpha", "beta"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// The bug returned only alpha because the API decoded just the first value.
	var got []string
	for _, release := range releases {
		got = append(got, release.Project)
	}
	slices.Sort(got)
	want := []string{"alpha", "beta"}
	if !slices.Equal(got, want) {
		t.Errorf("got projects %v, want %v", got, want)
	}
}

func TestReleasesListMultiValueFilters(t *testing.T) {
	// Two stable releases share a published name but belong to different projects.
	snap := releaseFixture("microceph", "microceph", "latest")
	charm := releaseFixture("charm-microceph", "microceph", "squid")
	charm.ArtifactType = dto.ArtifactCharm

	mon := releaseFixture("ceph-charms", "ceph-mon", "reef")
	mon.ArtifactType = dto.ArtifactCharm
	mon.Channels[0].Risk = dto.ReleaseRiskEdge
	mon.Channels[0].Branch = "preview"
	mon.Channels[0].Channel = "reef/edge/preview"

	// An unrelated release catches filters that accidentally return everything.
	other := releaseFixture("other", "other", "1.0")
	other.Channels[0].Risk = dto.ReleaseRiskBeta
	other.Channels[0].Branch = "testing"
	other.Channels[0].Channel = "1.0/beta/testing"
	c := newReleaseTestClient(t, snap, charm, mon, other)

	projects := []string{"microceph", "charm-microceph", "ceph-charms"}
	reversed := []string{"ceph-charms", "charm-microceph", "microceph"}
	type releases = []*dto.PublishedArtifactSnapshot
	all := releases{&snap, &charm, &mon}
	for _, tc := range []struct {
		name string
		opts client.ReleasesListOptions
		want releases
	}{
		{"snap alone", client.ReleasesListOptions{Projects: []string{"microceph"}}, releases{&snap}},
		{"charm alone", client.ReleasesListOptions{Projects: []string{"charm-microceph"}}, releases{&charm}},
		{"mon alone", client.ReleasesListOptions{Projects: []string{"ceph-charms"}}, releases{&mon}},
		{"three projects", client.ReleasesListOptions{Projects: projects}, all},
		{"reversed projects", client.ReleasesListOptions{Projects: reversed}, all},
		{"stable only", client.ReleasesListOptions{Projects: projects, Risks: []string{"stable"}}, releases{&snap, &charm}},
		{"names", client.ReleasesListOptions{Names: []string{"microceph", "ceph-mon"}}, all},
		{"tracks", client.ReleasesListOptions{Tracks: []string{"latest", "reef"}}, releases{&snap, &mon}},
		{"branches", client.ReleasesListOptions{Branches: []string{"risc-v", "preview"}}, all},
		{"risks", client.ReleasesListOptions{Risks: []string{"stable", "edge"}}, all},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := c.ReleasesList(t.Context(), tc.opts)
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != len(tc.want) {
				t.Errorf("got %d releases, want %d", len(rows), len(tc.want))
			}
			for _, want := range tc.want {
				found := slices.ContainsFunc(rows, func(row dto.ReleaseListEntry) bool {
					return row.Project == want.Project && row.ArtifactType == want.ArtifactType && row.Name == want.Name
				})
				if !found {
					t.Errorf("missing %s %q from project %q", want.ArtifactType, want.Name, want.Project)
				}
			}
		})
	}
}

// newReleaseTestClient connects the Go client to the real API with an isolated cache.
func newReleaseTestClient(t *testing.T, releases ...dto.PublishedArtifactSnapshot) *client.Client {
	t.Helper()
	application := newEphemeralTestApp(t, &config.Config{})
	cache, err := application.ReleaseCache()
	if err != nil {
		t.Fatal(err)
	}
	for _, release := range releases {
		if err := cache.Store(t.Context(), release); err != nil {
			t.Fatalf("Store(%s): %v", release.Project, err)
		}
	}

	srv, base := startTestServer(t)
	t.Cleanup(func() { srv.Shutdown(context.Background()) })
	RegisterReleasesAPI(srv.API(), application)
	return client.NewClient(base)
}

func TestReleasesShowEndpointRequiresTypeWhenNameMatchesMultipleArtifactTypes(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	application := newEphemeralTestApp(t, &config.Config{})
	cache, err := application.ReleaseCache()
	if err != nil {
		t.Fatalf("ReleaseCache() error = %v", err)
	}
	defer application.Close()

	snap := releaseFixture("openstack", "keystone", "latest")
	charm := releaseFixture("openstack", "keystone", "2024.1")
	charm.ArtifactType = dto.ArtifactCharm
	if err := cache.Store(context.Background(), snap); err != nil {
		t.Fatalf("Store(snap) error = %v", err)
	}
	if err := cache.Store(context.Background(), charm); err != nil {
		t.Fatalf("Store(charm) error = %v", err)
	}

	srv, base := startTestServer(t)
	defer srv.Shutdown(context.Background())
	RegisterReleasesAPI(srv.API(), application)

	resp, err := http.Get(base + "/api/v1/releases?name=keystone")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected list 200, got %d", resp.StatusCode)
	}
	var list struct {
		Releases []dto.ReleaseListEntry `json:"releases"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	if len(list.Releases) != 2 {
		t.Fatalf("list releases = %+v, want both snap and charm rows", list.Releases)
	}

	resp2, err := http.Get(base + "/api/v1/releases/keystone")
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusConflict {
		t.Fatalf("expected show 409, got %d", resp2.StatusCode)
	}
	var apiErr struct {
		Detail string `json:"detail"`
	}
	if err := json.NewDecoder(resp2.Body).Decode(&apiErr); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"multiple artifact types", "charm, snap", "use the type filter"} {
		if !strings.Contains(apiErr.Detail, want) {
			t.Fatalf("error detail %q missing %q", apiErr.Detail, want)
		}
	}

	resp3, err := http.Get(base + "/api/v1/releases/keystone?type=charm")
	if err != nil {
		t.Fatal(err)
	}
	defer resp3.Body.Close()
	if resp3.StatusCode != http.StatusOK {
		t.Fatalf("expected typed show 200, got %d", resp3.StatusCode)
	}
}

func releaseFixture(project, name, track string) dto.PublishedArtifactSnapshot {
	return dto.PublishedArtifactSnapshot{
		Project:      project,
		Name:         name,
		ArtifactType: dto.ArtifactSnap,
		Tracks:       []string{track},
		Channels: []dto.ReleaseChannelSnapshot{{
			Track:     track,
			Risk:      dto.ReleaseRiskStable,
			Branch:    "risc-v",
			Channel:   track + "/stable/risc-v",
			UpdatedAt: time.Now().UTC(),
			Targets:   []dto.ReleaseTargetSnapshot{{Architecture: "amd64", Revision: 12, Version: "1.2.3"}},
		}},
		UpdatedAt: time.Now().UTC(),
	}
}
