// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles/httpapi"
)

// The module's fragment lists the routes the handler serves, each on the
// internal port.
func TestTheFragmentListsTheWorkspaceRoutes(t *testing.T) {
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	var listed []string
	for _, e := range api.Endpoints(spec) {
		p := e.Pattern()
		if e.Module != "assistant" || !strings.Contains(p, "/workspace") && !strings.Contains(p, "/attachments/") {
			continue
		}
		if e.Access != api.AccessInternal {
			t.Errorf("%s: x-access %q, want internal", p, e.Access)
		}
		listed = append(listed, p)
	}
	if want := slices.Sorted(slices.Values(httpapi.Patterns)); !slices.Equal(slices.Sorted(slices.Values(listed)), want) {
		t.Errorf("the fragment lists %v, the handler serves %v", listed, want)
	}
}

// The client turns the api's refusals back into workfiles' errors, and
// any other 404 (a run that is none, or not the caller's) into
// ErrNotFound without more.
func TestTheClientReadsTheApisRefusals(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("path") {
		case "bad":
			w.Header().Set("X-Aiyori-Problem", "path")
			w.WriteHeader(http.StatusBadRequest)
		case "big":
			w.Header().Set("X-Aiyori-Problem", "full")
			w.WriteHeader(http.StatusRequestEntityTooLarge)
		case "missing":
			w.Header().Set("X-Aiyori-Problem", "nofile")
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	base, _ := url.Parse(srv.URL)
	c := httpapi.NewClient(base, srv.Client(), workfiles.Bounds{MaxBytes: 1 << 20})
	for path, want := range map[string]error{"bad": workfiles.ErrPath, "big": workfiles.ErrFull, "missing": workfiles.ErrNoFile, "other": assistant.ErrNotFound} {
		if _, _, err := c.Read(t.Context(), uuid.NewV7(), path); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", path, err, want)
		}
	}
	if httpapi.NewClient(nil, nil, workfiles.Bounds{}) != nil {
		t.Error("a client without the api")
	}
}
