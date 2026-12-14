// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package scanningtest holds in-memory fakes of the scanning module's
// ports, for its tests and the module list's (wire/wiretest).
package scanningtest

import (
	"context"
	"io"
	"sync"

	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/modules/scanning"
)

// Store keeps the settings in memory and counts the changes it told.
type Store struct {
	mu      sync.Mutex
	config  *scanning.Config
	changes int
}

// Config implements scanning.Store.
func (s *Store) Config(context.Context) (scanning.Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.config == nil {
		return scanning.Config{}, scanning.ErrNotFound
	}
	return *s.config, nil
}

// Save implements scanning.Store.
func (s *Store) Save(_ context.Context, c scanning.Config) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.config, s.changes = &c, s.changes+1
	return nil
}

// Changes is how often scanning.EventChanged was written.
func (s *Store) Changes() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.changes
}

// Scanner answers every file with Verdict, or Err, and records the
// address and the bytes of each.
type Scanner struct {
	Verdict files.Verdict
	Err     error
	mu      sync.Mutex
	urls    []string
	bodies  []string
}

// Scan implements scanning.Scanner.
func (s *Scanner) Scan(_ context.Context, url string, f files.ScanFile) (files.Verdict, error) {
	body, err := io.ReadAll(f.Body)
	if err != nil {
		return files.Verdict{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.urls, s.bodies = append(s.urls, url), append(s.bodies, string(body))
	return s.Verdict, s.Err
}

// Scanned are the addresses and the bytes sent, in order.
func (s *Scanner) Scanned() (urls, bodies []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.urls...), append([]string(nil), s.bodies...)
}
