// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"encoding/json/v2"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/agents/internal/httpapi"
)

// step is what getMessage answers of the reply next: its text, state and
// what it waits for.
type step struct {
	text    string
	state   api.AnswerState
	waiting bool
}

// fakeAPI answers the operations the endpoints call, for a key that
// reaches the channels in reach only: an assistant that answers each
// message with the steps of script, and, after a confirmation is decided,
// with those of after.
type fakeAPI struct {
	mu            sync.Mutex
	assistant     uuid.UUID
	dm            uuid.UUID
	reach         []uuid.UUID
	script, after []step
	posted        []api.NewMessage
	postedIn      []uuid.UUID
	reply         api.Message
	steps         []step
	confirmation  *api.AgentConfirmation
	decided       []bool
	// key is the API key the requests come with; posts gets a value for
	// each post when set.
	key   uuid.UUID
	posts chan struct{}
}

func newFake(t *testing.T, script, after []step) *fakeAPI {
	t.Helper()
	f := &fakeAPI{assistant: uuid.NewV7(), dm: uuid.NewV7(), script: script, after: after, key: uuid.NewV7()}
	f.reach = []uuid.UUID{uuid.NewV7(), f.dm}
	return f
}

func (f *fakeAPI) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/directory/entries", func(w http.ResponseWriter, r *http.Request) {
		var items []api.DirectoryEntry
		if r.URL.Query().Get("id") == f.assistant.String() {
			items = append(items, api.DirectoryEntry{Id: types.UUID(f.assistant), Kind: api.KindAgent, Runtime: new(api.AgentRuntimeHosted), DisplayName: "Helper"})
		}
		answer(w, api.DirectoryEntryList{Items: items})
	})
	mux.HandleFunc("POST /api/v1/direct-channels", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, api.Channel{Id: types.UUID(f.dm)})
	})
	mux.HandleFunc("POST /api/v1/channels/{channelId}/messages", f.post)
	mux.HandleFunc("GET /api/v1/messages/{messageId}", f.message)
	mux.HandleFunc("GET /api/v1/proposals", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		list := api.ProposalList{Items: []api.Proposal{}}
		if f.confirmation != nil && r.URL.Query().Get("kind") == "toolCall" {
			raw, _ := json.Marshal(*f.confirmation)
			var details map[string]any
			_ = json.Unmarshal(raw, &details)
			list.Items = append(list.Items, api.Proposal{Id: f.confirmation.Id, Kind: "toolCall", Decidable: true, Details: details})
		}
		answer(w, list)
	})
	mux.HandleFunc("POST /api/v1/proposals/{id}/acceptance", func(w http.ResponseWriter, r *http.Request) { f.decide(w, r, true) })
	mux.HandleFunc("POST /api/v1/proposals/{id}/rejection", func(w http.ResponseWriter, r *http.Request) { f.decide(w, r, false) })
	return mux
}

func (f *fakeAPI) post(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ch := uuid.MustParse(r.PathValue("channelId"))
	if !slices.Contains(f.reach, ch) {
		http.Error(w, `{"status":404,"title":"Not Found"}`, http.StatusNotFound)
		return
	}
	var in api.NewMessage
	if err := json.UnmarshalRead(r.Body, &in); err != nil {
		http.Error(w, "bad", http.StatusBadRequest)
		return
	}
	f.posted, f.postedIn = append(f.posted, in), append(f.postedIn, ch)
	if f.posts != nil {
		f.posts <- struct{}{}
	}
	id := types.UUID(uuid.NewV7())
	root := id
	if in.ThreadRootId != nil {
		root = *in.ThreadRootId
	}
	if ch == f.dm {
		root = types.UUID{}
	}
	f.reply = api.Message{
		Id: types.UUID(uuid.NewV7()), ChannelId: types.UUID(ch), AuthorId: types.UUID(f.assistant),
		Answer: &api.Answer{State: api.AnswerStateQueued},
	}
	if root != (types.UUID{}) {
		f.reply.ThreadRootId = &root
	}
	f.steps = slices.Clone(f.script)
	w.WriteHeader(http.StatusCreated)
	answer(w, api.Message{Id: id, ChannelId: types.UUID(ch), Answers: &[]types.UUID{f.reply.Id}})
}

// message answers the reply, one step further on each read.
func (f *fakeAPI) message(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.PathValue("messageId") != f.reply.Id.String() {
		http.Error(w, `{"status":404}`, http.StatusNotFound)
		return
	}
	if len(f.steps) > 0 {
		s := f.steps[0]
		f.steps = f.steps[1:]
		f.reply.Markdown, f.reply.Answer = s.text, &api.Answer{State: s.state}
		if s.waiting {
			f.reply.Answer.WaitingFor = new(api.AnswerWaitingForConfirmation)
			f.confirmation = &api.AgentConfirmation{
				Id: types.UUID(uuid.NewV7()), ReplyId: f.reply.Id, Tool: "mail__send", Target: "connectors/mail/send",
				Input: map[string]any{"to": "a@example.org"}, State: api.AgentConfirmationStatePending, ExpiresAt: time.Now().Add(time.Hour),
			}
		}
	}
	answer(w, f.reply)
}

func (f *fakeAPI) decide(w http.ResponseWriter, r *http.Request, confirm bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.confirmation == nil || r.PathValue("id") != f.confirmation.Id.String() {
		http.Error(w, `{"status":409}`, http.StatusConflict)
		return
	}
	var a api.ProposalAcceptance
	if confirm {
		if err := json.UnmarshalRead(r.Body, &a); err != nil || a.Edits == nil || (*a.Edits)["callHash"] != f.confirmation.CallHash {
			http.Error(w, "bad", http.StatusUnprocessableEntity)
			return
		}
	}
	f.decided = append(f.decided, confirm)
	f.confirmation = nil
	f.steps = slices.Clone(f.after)
	if !confirm {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	answer(w, api.ProposalOutcome{Kind: "toolCall", Details: map[string]any{}})
}

func answer(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.MarshalWrite(w, v)
}

// endpoints are the endpoints on f for f's key, which may follow one
// answer at a time. Wait only catches a hang: every script settles, or
// its test ends the request, however busy the machine.
func endpoints(t *testing.T, f *fakeAPI) http.Handler {
	t.Helper()
	h, err := httpapi.New(f.handler(), httpapi.Settings{
		PublicURL: "https://chat.example", Wait: time.Minute, FollowEvery: time.Millisecond, FollowMax: 2 * time.Millisecond,
		MaxFollows: 4, MaxFollowsPerKey: 1, MaxDepth: 3, MaxRequest: 1 << 16,
	})
	if err != nil {
		t.Fatal(err)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		p := identity.Principal{UserID: uuid.NewV7(), KeyID: f.key}
		f.mu.Unlock()
		h.ServeHTTP(w, r.WithContext(identity.WithPrincipal(r.Context(), p)))
	})
}
