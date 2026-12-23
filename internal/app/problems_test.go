// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// The problem types the API answers a module's errors with.

// typing is a module that owns errs at status and names every error it
// is asked about as claim, a type it declares.
func typing(status int, claim api.ProblemType, errs ...error) module.Built {
	return module.Built{
		Status: func(err error) (int, bool) {
			return status, slices.ContainsFunc(errs, func(e error) bool { return errors.Is(err, e) })
		},
		Types: []api.ProblemType{claim},
		Type:  func(error) (api.ProblemType, bool) { return claim, true },
	}
}

// answered is the status and type the problem writer of p answers err with.
func answered(t *testing.T, p problems, err error) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	problemWriter(slog.New(slog.DiscardHandler), p)(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPatch, "/api/v1/things/x", nil), err)
	var body struct {
		Type string `json:"type"`
	}
	err = json.Unmarshal(rec.Body.Bytes(), &body)
	if err != nil {
		t.Fatal(err)
	}
	return rec.Code, strings.TrimPrefix(body.Type, api.ProblemTypeBase)
}

// A module's error with a type of its own is answered as that type; the
// type takes neither the core's errors (sign in again), another module's
// error nor another status than the error's.
func TestAModuleNamesTheTypeOfItsOwnProblemsOnly(t *testing.T) {
	t.Parallel()
	mine, theirs, invalid := io.ErrUnexpectedEOF, io.ErrClosedPipe, io.ErrShortWrite
	p, err := problemsOf([]module.Built{
		typing(http.StatusConflict, api.ProblemNameTaken, mine),
		typing(http.StatusUnprocessableEntity, api.ProblemVersionStale, invalid),
		{Status: func(err error) (int, bool) { return http.StatusConflict, errors.Is(err, theirs) }},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name   string
		err    error
		status int
		want   string
	}{
		{"its own", mine, http.StatusConflict, "name-taken"},
		{"sign in again", fmt.Errorf("%w: %w", mine, identity.ErrSignInAgain), http.StatusForbidden, "sign-in-again"},
		{"another status", invalid, http.StatusUnprocessableEntity, "unprocessable"},
		{"another module's", theirs, http.StatusConflict, "conflict"},
	} {
		status, got := answered(t, p, c.err)
		if status != c.status || got != c.want {
			t.Errorf("%s: %d %s, want %d %s", c.name, status, got, c.status, c.want)
		}
	}
}

// A module declares its types; a core type or one another module declares
// is refused when the API is built.
func TestAModuleDeclaresTypesNoOtherPartHas(t *testing.T) {
	t.Parallel()
	for name, built := range map[string][]module.Built{
		"a core type":    {typing(http.StatusForbidden, api.ProblemSignInAgain)},
		"a general type": {typing(http.StatusConflict, api.ProblemConflict)},
		"twice":          {typing(http.StatusConflict, api.ProblemNameTaken), typing(http.StatusConflict, api.ProblemNameTaken)},
	} {
		_, err := problemsOf(built)
		if err == nil {
			t.Errorf("%s: taken", name)
		}
	}
	stale := typing(http.StatusConflict, api.ProblemVersionStale)
	_, err := problemsOf([]module.Built{stale, stale})
	if err != nil {
		t.Errorf("a type modules share: %v", err)
	}
}
