// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package scanningtest holds in-memory fakes of the scanning module's
// ports, for its tests and the module list's (wire/wiretest).
package scanningtest

import (
	"context"
	"fmt"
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

// Save implements scanning.Store. It refuses what the table's checks
// refuse, so a test cannot save what the database would not.
func (s *Store) Save(_ context.Context, c scanning.Config) error {
	if err := fits(c); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.config, s.changes = &c, s.changes+1
	return nil
}

// fits is the settings table's checks (migration 00001).
func fits(c scanning.Config) error {
	switch {
	case c.Mode != scanning.ModeOff && c.Mode != scanning.ModeICAP,
		len([]rune(c.URL)) > 500,
		c.MaxSize < scanning.MinMaxSize || c.MaxSize > scanning.MaxMaxSize,
		c.OverLimit != scanning.OverLimitStore && c.OverLimit != scanning.OverLimitRefuse,
		c.Unreachable != scanning.UnreachableHold && c.Unreachable != scanning.UnreachableRelease,
		c.ReleaseAfter < scanning.MinReleaseAfter || c.ReleaseAfter > scanning.MaxReleaseAfter,
		c.BackfillPerMinute < scanning.MinBackfillPerMinute || c.BackfillPerMinute > scanning.MaxBackfillPerMinute:
		return fmt.Errorf("scanningtest: the settings break a check of the table: %+v", c)
	}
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
