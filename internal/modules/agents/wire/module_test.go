// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"net/http"
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/agents"
	"github.com/data-insights-ai/aiyori/internal/modules/agents/internal/httpapi"
)

// The fragment lists the routes the endpoints serve, each POST with the
// body limit the endpoints read.
func TestTheFragmentListsTheEndpoints(t *testing.T) {
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	var listed []string
	for _, e := range api.Endpoints(spec) {
		if e.Module != agents.ModuleName {
			continue
		}
		listed = append(listed, e.Pattern())
		if limit, _ := e.Extensions["x-body-limit"].(float64); e.Method == http.MethodPost && int64(limit) != maxRequest {
			t.Errorf("%s: x-body-limit %v, the endpoints read %d", e.Pattern(), limit, maxRequest)
		}
	}
	if want := slices.Sorted(slices.Values(httpapi.Patterns)); !slices.Equal(slices.Sorted(slices.Values(listed)), want) {
		t.Errorf("the fragment lists %v, the endpoints serve %v", listed, want)
	}
}

// The module builds its endpoint on the api's operations, and refuses a
// core without the public URL its cards name.
func TestTheEndpointBuildsOnTheOperations(t *testing.T) {
	core := moduletest.Core(t)
	p, err := build(core)
	if err != nil || p.Endpoint == nil || p.Endpoint.PerCall {
		t.Fatalf("%+v, %v", p.Endpoint, err)
	}
	if _, err := p.Endpoint.Serve(module.Calls{Operations: http.NotFoundHandler()}); err != nil {
		t.Error(err)
	}
	core.PublicURL = nil
	if _, err := build(core); err == nil {
		t.Error("built without a public URL")
	}
}
