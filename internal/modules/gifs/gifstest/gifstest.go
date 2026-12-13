// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package gifstest holds in-memory fakes of the gifs module's ports, for
// its tests and the module list's (wire/wiretest).
package gifstest

import (
	"context"
	"io"
	"slices"
	"strings"
	"sync"

	"github.com/data-insights-ai/aiyori/internal/modules/gifs"
)

// Store keeps the settings in memory and counts the changes it told.
type Store struct {
	mu      sync.Mutex
	config  *gifs.Config
	changes int
}

// Config implements gifs.Store.
func (s *Store) Config(context.Context) (gifs.Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.config == nil {
		return gifs.Config{}, gifs.ErrNotFound
	}
	return *s.config, nil
}

// Save implements gifs.Store.
func (s *Store) Save(_ context.Context, c gifs.Config) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.config, s.changes = &c, s.changes+1
	return nil
}

// Changes is how often gifs.EventChanged was written.
func (s *Store) Changes() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.changes
}

// Provider answers every search with Found and every image with its id,
// and records what each search sent.
type Provider struct {
	Found []gifs.Gif
	mu    sync.Mutex
	asked []Search
}

// Search is what one search sent to the provider.
type Search struct {
	Key, Query string
	Limit      int
}

// Search implements gifs.Provider.
func (p *Provider) Search(_ context.Context, key, query string, limit int) ([]gifs.Gif, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked = append(p.asked, Search{Key: key, Query: query, Limit: limit})
	return slices.Clone(p.Found), nil
}

// Image implements gifs.Provider: "GIF89a" and the id, and " still" for
// the first frame.
func (p *Provider) Image(_ context.Context, id string, still bool) (gifs.File, error) {
	body := "GIF89a" + id
	if still {
		body += " still"
	}
	return gifs.File{Body: io.NopCloser(strings.NewReader(body)), Length: int64(len(body))}, nil
}

// Searches returns what the searches sent so far.
func (p *Provider) Searches() []Search {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.asked)
}

var (
	_ gifs.Store    = (*Store)(nil)
	_ gifs.Provider = (*Provider)(nil)
)
