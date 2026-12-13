// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package realtime

import (
	"context"
	"log/slog"
	"strings"
	"testing"
)

// The work beside the node waits for a slot of its key instead of piling
// onto the stores, gives up when its time ends, and a panic in it is
// logged instead of ending the api.
func TestWorkBesideTheNodeIsBoundedAndRecovered(t *testing.T) {
	t.Parallel()
	rt := testRealtime(t)
	var log strings.Builder
	rt.logger = slog.New(slog.NewTextHandler(&log, nil))

	for range besidePerKey {
		release, ok := rt.besides.TryAcquire("person")
		if !ok {
			t.Fatal("no slot free")
		}
		defer release()
	}
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	if rt.besideNow(ended, "presence", "person", func(context.Context) { t.Error("ran without a slot") }) {
		t.Error("a task without a slot counts as run")
	}
	if !strings.Contains(log.String(), "presence found no slot") {
		t.Errorf("log: %s", log.String())
	}

	if rt.besideNow(t.Context(), "trim heads", "other", func(context.Context) { panic("broken") }) {
		t.Error("a task that panicked counts as run")
	}
	if !strings.Contains(log.String(), "trim heads panicked") {
		t.Errorf("log: %s", log.String())
	}
}
