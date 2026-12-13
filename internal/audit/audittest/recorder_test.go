// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package audittest_test

import (
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
)

func TestTheRecorderKeepsEntriesInOrder(t *testing.T) {
	var r audittest.Recorder
	r.Record(t.Context(), audit.Entry{Action: audit.UserDisabled})
	r.Record(t.Context(), audit.Entry{Action: audit.UserEnabled})
	if got := r.Actions(); !slices.Equal(got, []audit.Action{audit.UserDisabled, audit.UserEnabled}) {
		t.Errorf("actions %v", got)
	}
}
