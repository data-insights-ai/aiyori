// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package dictationtest holds in-memory fakes of the dictation module's
// ports, for its tests and the module list's (wire/wiretest).
package dictationtest

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/dictation"
)

// Store keeps the settings in memory and counts the changes it told.
type Store struct {
	mu      sync.Mutex
	config  *dictation.Config
	changes int
}

// Config implements dictation.Store.
func (s *Store) Config(context.Context) (dictation.Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.config == nil {
		return dictation.Config{}, dictation.ErrNotFound
	}
	return *s.config, nil
}

// Save implements dictation.Store.
func (s *Store) Save(_ context.Context, c dictation.Config) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.config, s.changes = &c, s.changes+1
	return nil
}

// Changes is how often dictation.EventChanged was written.
func (s *Store) Changes() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.changes
}

// Transcriber answers every recording with Text, or Err, and records
// what each sent.
type Transcriber struct {
	Text  string
	Err   error
	mu    sync.Mutex
	asked []dictation.Request
}

// Transcribe implements dictation.Transcriber.
func (t *Transcriber) Transcribe(_ context.Context, r dictation.Request) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.asked = append(t.asked, r)
	return t.Text, t.Err
}

// Requests returns what was sent so far.
func (t *Transcriber) Requests() []dictation.Request {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.asked)
}

// Limiter allows each key Max times.
type Limiter struct {
	Max  int
	mu   sync.Mutex
	used map[string]int
}

// Allow implements dictation.Limiter.
func (l *Limiter) Allow(_ context.Context, key string) (bool, time.Duration, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.used == nil {
		l.used = map[string]int{}
	}
	if l.used[key] >= l.Max {
		return false, time.Minute, nil
	}
	l.used[key]++
	return true, 0, nil
}

var (
	_ dictation.Store       = (*Store)(nil)
	_ dictation.Transcriber = (*Transcriber)(nil)
	_ dictation.Limiter     = (*Limiter)(nil)
)
