// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runfiles

import (
	"cmp"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
)

// served is the module's internal routes as the api serves them to the
// work role, whose certificate the api checked.
func served(f Files) http.Handler { return Handler(f) }

// The routes take a run's input and output by id and answer nothing else
// (the api answers the work role alone on them).
func TestTheRoutesAreARunsFilesAndKey(t *testing.T) {
	t.Parallel()
	h := served(Files{Inputs: sandbox.NewScriptInputs(nil, nil, nil), Keys: sandbox.NewScriptKeys(nil, nil, nil), Outputs: sandbox.NewRunOutputs(nil, nil, nil)})
	for _, path := range []string{"/internal/sandbox-runs/" + uuid.NewV7().String() + "/inputs/not-an-id", "/internal/other"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		if w.Code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", path, w.Code)
		}
	}
}

// claimRun is a running run of kind (a browser run when empty) whose call
// named names, with left files to give.
type claimRun struct {
	kind  sandbox.SandboxKind
	names []string
	left  int
}

func (c *claimRun) ClaimOutput(_ context.Context, _ uuid.UUID, file sandbox.OutputFile, _ int) (sandbox.OutputClaim, error) {
	kind := cmp.Or(c.kind, sandbox.SandboxBrowser)
	if c.left == 0 || !file.Fits(kind, c.names) {
		return sandbox.OutputClaim{}, assistant.ErrNotFound
	}
	c.left--
	return sandbox.OutputClaim{Kind: kind, ReplyID: uuid.NewV7(), AssistantID: uuid.NewV7()}, nil
}

type principals struct{}

func (principals) PrincipalOf(_ context.Context, id, _ uuid.UUID) (identity.Principal, error) {
	return identity.Principal{UserID: id, Role: identity.RoleMember}, nil
}

type answerFiles struct{ names, types []string }

func (a *answerFiles) AttachToAnswer(_ context.Context, _ uuid.UUID, in chat.Upload) (chat.Attachment, error) {
	a.names, a.types = append(a.names, in.Name), append(a.types, in.ContentType)
	return chat.Attachment{ID: uuid.NewV7()}, nil
}

// The work role hands a browser run's screenshot to the api, which
// attaches it while the run may still attach one: past that, or for a
// file that is no JPEG, which does not use up a file of the run, it
// answers without attaching.
func TestTheWorkRoleHandsScreenshotsToTheAPI(t *testing.T) {
	t.Parallel()
	files := &answerFiles{}
	mux := http.NewServeMux()
	mux.Handle("POST "+outputsPath, takeOutput(sandbox.NewRunOutputs(&claimRun{left: 1}, principals{}, files)))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	base, _ := url.Parse(srv.URL)
	c := &Client{base: base, http: srv.Client()}
	jpeg := []byte{0xff, 0xd8, 0xff, 0xe0}
	if _, err := c.Output(t.Context(), uuid.NewV7(), "no.svg", []byte("<svg/>")); err == nil {
		t.Error("the api took a file that is no JPEG")
	}
	id, err := c.Output(t.Context(), uuid.NewV7(), "screenshot-1.jpeg", jpeg)
	if err != nil || id == (uuid.UUID{}) || !slices.Equal(files.names, []string{"screenshot-1.jpeg"}) {
		t.Fatalf("output %s, %v, attached %v", id, err, files.names)
	}
	if _, err := c.Output(t.Context(), uuid.NewV7(), "screenshot-2.jpeg", jpeg); err == nil {
		t.Error("the api took more than the run may attach")
	}
}

// A script's result file reaches the answer only under a name its call
// asked for, with the type its bytes have, whatever the name says.
func TestAScriptsResultFileTakesItsTypeFromItsBytes(t *testing.T) {
	files := &answerFiles{}
	mux := http.NewServeMux()
	run := &claimRun{kind: sandbox.SandboxScript, names: []string{"report.csv"}, left: 3}
	mux.Handle("POST "+outputsPath, takeOutput(sandbox.NewRunOutputs(run, principals{}, files)))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	base, _ := url.Parse(srv.URL)
	c := &Client{base: base, http: srv.Client()}
	if _, err := c.Output(t.Context(), uuid.NewV7(), "other.csv", []byte("a,b\n")); err == nil {
		t.Error("the api took a file the call did not name")
	}
	if _, err := c.Output(t.Context(), uuid.NewV7(), "report.csv", []byte("<html><script>x</script></html>")); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(files.names, []string{"report.csv"}) || files.types[0] != "text/html; charset=utf-8" || run.left != 2 {
		t.Errorf("attached %v as %v, %d left", files.names, files.types, run.left)
	}
}

// The module's fragment lists the sandbox runs' routes the handler serves,
// each on the internal port.
func TestTheFragmentListsTheInternalRoutes(t *testing.T) {
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	var listed []string
	for _, e := range api.Endpoints(spec) {
		if e.Module != "assistant" || !strings.Contains(e.Pattern(), "/internal/sandbox-runs/") {
			continue
		}
		if e.Access != api.AccessInternal {
			t.Errorf("%s: x-access %q, want internal", e.Pattern(), e.Access)
		}
		listed = append(listed, e.Pattern())
	}
	if want := slices.Sorted(slices.Values(Patterns)); !slices.Equal(slices.Sorted(slices.Values(listed)), want) {
		t.Errorf("the fragment lists %v, the handler serves %v", listed, want)
	}
}
