// SPDX-FileCopyrightText: 2026 - gboutry
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/url"
	"strings"

	dto "github.com/canonical/sunbeam-watchtower/pkg/dto/v1"
)

// ReleasesListOptions holds query parameters for listing published artifact releases.
type ReleasesListOptions struct {
	Names        []string
	Projects     []string
	ArtifactType string
	Tracks       []string
	Branches     []string
	Risks        []string
}

// ReleasesList lists cached published artifact release rows.
func (c *Client) ReleasesList(ctx context.Context, opts ReleasesListOptions) ([]dto.ReleaseListEntry, error) {
	q := url.Values{}
	// setFilter writes to q, which c.get sends to the server for filtering.
	// Huma reads only the first value for each key and splits it on commas.
	// Encode --project alpha --project beta as project=alpha,beta. Calling
	// q.Add twice would send project=alpha&project=beta, so Huma would miss beta.
	setFilter := func(key string, values []string) {
		if len(values) > 0 {
			q.Set(key, strings.Join(values, ","))
		}
	}
	setFilter("name", opts.Names)
	setFilter("project", opts.Projects)
	setFilter("track", opts.Tracks)
	setFilter("branch", opts.Branches)
	setFilter("risk", opts.Risks)
	if opts.ArtifactType != "" {
		q.Set("type", opts.ArtifactType)
	}
	var result struct {
		Releases []dto.ReleaseListEntry `json:"releases"`
	}
	err := c.get(ctx, "/api/v1/releases", q, &result)
	return result.Releases, err
}

// ReleasesShowOptions holds query parameters for showing one published artifact.
type ReleasesShowOptions struct {
	ArtifactType string
	Track        string
	Branch       string
}

// ReleasesShow fetches the cached full matrix for one published artifact.
func (c *Client) ReleasesShow(ctx context.Context, name string, opts ReleasesShowOptions) (*dto.ReleaseShowResult, error) {
	q := url.Values{}
	if opts.ArtifactType != "" {
		q.Set("type", opts.ArtifactType)
	}
	if opts.Track != "" {
		q.Set("track", opts.Track)
	}
	if opts.Branch != "" {
		q.Set("branch", opts.Branch)
	}
	var result dto.ReleaseShowResult
	err := c.get(ctx, "/api/v1/releases/"+url.PathEscape(name), q, &result)
	return &result, err
}
