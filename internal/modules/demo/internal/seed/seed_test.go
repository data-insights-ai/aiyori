// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package seed

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// fakeAPI answers the operations the seed calls, keeping what they made,
// and counts every change.
type fakeAPI struct {
	mu         sync.Mutex
	t          *testing.T
	origin     string
	people     []Person
	changes    []string
	keys       map[string]bool // the personas' tokens
	channels   []api.Channel
	messages   map[string][]api.Message
	groups     []api.Group
	assistants []api.Assistant
	skills     []api.Skill
	hooks      []api.AssistantHook
	workspace  string
}

func newFakeAPI(t *testing.T) (*fakeAPI, *httptest.Server) {
	f := &fakeAPI{t: t, keys: map[string]bool{}, messages: map[string][]api.Message{}}
	for i := range 4 {
		p := Person{ID: uuid.New(), Admin: i == 0, Token: uuid.New().String()}
		f.people = append(f.people, p)
		f.keys[p.Token] = true
	}
	server := httptest.NewTLSServer(f.routes())
	t.Cleanup(server.Close)
	f.origin = server.URL
	return f, server
}

func (f *fakeAPI) routes() http.Handler {
	mux := http.NewServeMux()
	f.workspaceRoutes(mux)
	f.chatRoutes(mux)
	f.assistantRoutes(mux)
	return mux
}

// keyed lets through only calls with a live key, as the seed's changes are.
func (f *fakeAPI) keyed(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		live := f.keys[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
		if r.Method != http.MethodGet {
			f.changes = append(f.changes, r.Method+" "+r.URL.Path)
		}
		f.mu.Unlock()
		if !live {
			http.Error(w, "no key", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func (f *fakeAPI) reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.MarshalWrite(w, v); err != nil {
		f.t.Error(err)
	}
}

func (f *fakeAPI) read(r *http.Request, v any) {
	if err := json.UnmarshalRead(r.Body, v); err != nil {
		f.t.Error(err)
	}
}

func httpClient(server *httptest.Server) *http.Client { return server.Client() }

func TestTheSeedCreatesTheWorkspaceOnceThroughTheAPI(t *testing.T) {
	f, server := newFakeAPI(t)
	if err := Seed(t.Context(), httpClient(server), f.origin, "de", f.people); err != nil {
		t.Fatal(err)
	}
	first := len(f.changes)
	if f.workspace != "Aiyori Demo" || len(f.channels) != 3 || len(f.groups) != 1 || len(f.assistants) != 1 || len(f.skills) != 1 || len(f.hooks) != 1 {
		t.Fatalf("workspace %q, %d channels, %d groups, %d assistants, %d skills, %d hooks",
			f.workspace, len(f.channels), len(f.groups), len(f.assistants), len(f.skills), len(f.hooks))
	}
	if *f.channels[0].Name != "allgemein" || !strings.Contains(f.messages[f.channels[0].Id.String()][0].Markdown, "Willkommen") {
		t.Errorf("not the German seed: %q", *f.channels[0].Name)
	}
	general := f.messages[f.channels[0].Id.String()]
	if question := general[len(general)-1]; !strings.HasPrefix(question.Markdown, "<@"+f.assistants[0].Id.String()+">") || question.ThreadRootId == nil {
		t.Errorf("the assistant is not asked in the thread: %+v", question)
	}
	if product := f.messages[f.channels[1].Id.String()]; len(product[0].Attachments) != 1 {
		t.Errorf("the roadmap is not attached: %+v", product[0])
	}
	if h := f.hooks[0]; h.Action != api.AssistantHookActionConfirm || len(h.Tools) != 1 || h.Tools[0] != "react" {
		t.Errorf("hook %+v", h)
	}
	if !f.skills[0].Approved {
		t.Error("the skill is not approved")
	}

	if err := Seed(t.Context(), httpClient(server), f.origin, "de", f.people); err != nil {
		t.Fatal(err)
	}
	// The second run only sets the workspace's settings and titles again.
	for _, c := range f.changes[first:] {
		if c != "PATCH /api/v1/workspace/settings" && c != "PATCH /api/v1/me/profile" {
			t.Errorf("the second run changed %s", c)
		}
	}
}

func TestTheSeedNeedsThePersonsAndAKnownLanguage(t *testing.T) {
	f, server := newFakeAPI(t)
	if err := Seed(t.Context(), httpClient(server), f.origin, "fr", f.people); err == nil {
		t.Error("a seed in French")
	}
	if err := Seed(t.Context(), httpClient(server), f.origin, "en", f.people[1:]); err == nil {
		t.Error("a seed without the admin")
	}
}
