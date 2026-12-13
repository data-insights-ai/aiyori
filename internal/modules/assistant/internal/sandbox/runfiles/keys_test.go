// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runfiles

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
)

// noKeyRuns knows one run that may have a key.
type noKeyRuns struct{ run uuid.UUID }

func (n noKeyRuns) KeyRun(_ context.Context, id uuid.UUID) (sandbox.KeyRun, error) {
	if id != n.run {
		return sandbox.KeyRun{}, assistant.ErrNotFound
	}
	return sandbox.KeyRun{RequestedBy: uuid.NewV7(), ChannelID: uuid.NewV7(), Timeout: time.Minute}, nil
}

type fixedIssuer struct{ deleted []uuid.UUID }

func (*fixedIssuer) IssueRunKey(context.Context, serviceaccounts.RunKey) (identity.IssuedAPIKey, error) {
	return identity.IssuedAPIKey{Token: "aiyori_a_b"}, nil
}

func (f *fixedIssuer) DeleteRunKey(_ context.Context, id uuid.UUID) error {
	f.deleted = append(f.deleted, id)
	return nil
}

// The work role gets a run's key only for a run that may have one,
// uncached, and deletes it.
func TestOnlyTheWorkRoleGetsARunsKey(t *testing.T) {
	t.Parallel()
	run, keys := uuid.NewV7(), &fixedIssuer{}
	h := served(Files{
		Inputs: sandbox.NewScriptInputs(nil, nil, nil), Keys: sandbox.NewScriptKeys(noKeyRuns{run}, keys, nil), Outputs: sandbox.NewRunOutputs(nil, nil, nil),
	})
	call := func(method string, id uuid.UUID) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), method, "/internal/sandbox-runs/"+id.String()+"/key", nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := call(http.MethodPost, uuid.NewV7()); w.Code != http.StatusNotFound {
		t.Errorf("another run: %d, want 404", w.Code)
	}
	w := call(http.MethodPost, run)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"token":"aiyori_a_b"`) || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("the run: %d %s %v", w.Code, w.Body, w.Header())
	}
	if w := call(http.MethodDelete, run); w.Code != http.StatusNoContent || len(keys.deleted) != 1 {
		t.Errorf("delete: %d, deleted %v", w.Code, keys.deleted)
	}
}
