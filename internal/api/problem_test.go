// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package api_test

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
)

func TestEveryProblemTypeIsDocumented(t *testing.T) {
	page, err := os.ReadFile("../../docs/reference/problems.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, typ := range api.ProblemTypes() {
		if !strings.Contains(string(page), "\n### "+typ.Name+"\n") {
			t.Errorf("docs/reference/problems.md has no section ### %s", typ.Name)
		}
		if !strings.HasPrefix(typ.URI(), "https://") || api.StatusProblem(typ.Status).Status != typ.Status {
			t.Errorf("%s: %s", typ.Name, typ.URI())
		}
	}
}

func TestAProblemNamesItsTypeAndTheRequest(t *testing.T) {
	rec := httptest.NewRecorder()
	rec.Header().Set("X-Request-Id", "req-1")

	api.WriteProblem(rec, api.StatusProblem(http.StatusNotFound), "no such channel")

	var got api.Problem
	err := json.Unmarshal(rec.Body.Bytes(), &got)
	if err != nil || rec.Code != http.StatusNotFound || got.Type != api.ProblemTypeBase+"not-found" ||
		got.Instance == nil || *got.Instance != "req-1" || got.Detail == nil || rec.Header().Get("Content-Type") != "application/problem+json" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if typ := api.StatusProblem(http.StatusTeapot); typ.URI() != "about:blank" || typ.Status != http.StatusTeapot {
		t.Errorf("a status without a type: %+v", typ)
	}
}
