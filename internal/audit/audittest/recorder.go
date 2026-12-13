// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package audittest is an in-memory recorder for the tests of the modules
// that record audit entries.
package audittest

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/audit"
)

// Recorder keeps every entry recorded through it.
type Recorder struct {
	mu      sync.Mutex
	entries []audit.Entry
}

// Record implements the modules' audit ports.
func (r *Recorder) Record(_ context.Context, e audit.Entry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.entries = append(r.entries, e)
}

// Entries returns what was recorded, oldest first.
func (r *Recorder) Entries() []audit.Entry {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.entries)
}

// Actions returns the actions recorded, oldest first.
func (r *Recorder) Actions() []audit.Action {
	var out []audit.Action
	for _, e := range r.Entries() {
		out = append(out, e.Action)
	}
	return out
}

// Last is the newest entry; the test fails when nothing was recorded.
func (r *Recorder) Last(t testing.TB) audit.Entry {
	t.Helper()
	entries := r.Entries()
	if len(entries) == 0 {
		t.Fatal("nothing recorded")
	}
	return entries[len(entries)-1]
}
