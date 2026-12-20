// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"net/http"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/notify/notifytest"
)

// readable reads every channel: the person who asked is still in it.
type readable struct{}

func (readable) Channel(_ context.Context, id uuid.UUID) (chat.ChannelView, error) {
	return chat.ChannelView{Channel: chat.Channel{ID: id}}, nil
}

func (readable) Channels(_ context.Context, ids []uuid.UUID) ([]chat.ChannelView, error) {
	out := make([]chat.ChannelView, len(ids))
	for i, id := range ids {
		out[i] = chat.ChannelView{Channel: chat.Channel{ID: id}}
	}
	return out, nil
}

// A tool call that waits for the person who asked is among their
// proposals: accepted with the hash of the call shown, refused without
// one; anyone else finds none.
func TestAToolCallIsDecidedThroughTheProposals(t *testing.T) {
	person, other := uuid.NewV7(), uuid.NewV7()
	as := &person
	store := assistanttest.NewHooks()
	rules := hooks.NewService(hooks.Ports{Store: store, Channels: readable{}, Audit: &audittest.Recorder{}})
	h := httpapi.NewHandlers(nil, httpapi.Parts{Hooks: rules})
	problem := func(w http.ResponseWriter, _ *http.Request, err error) {
		status, ok := httpapi.Status(err)
		if !ok {
			status, ok = notifytest.ProposalStatus(err)
		}
		if !ok {
			status = http.StatusInternalServerError
		}
		apitest.Error(w, err, status)
	}
	strict := api.NewStrictHandlerWithOptions(all{Handlers: h, ProposalsAPI: notifytest.ProposalHandlers(h.Proposals())}, nil,
		api.StrictHTTPServerOptions{ResponseErrorHandlerFunc: problem, RequestErrorHandlerFunc: problem})
	routes := apitest.Routes(t, strict)
	server := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := identity.WithPrincipal(r.Context(), identity.Principal{UserID: *as, Role: identity.RoleMember, SessionID: uuid.NewV7()})
		routes.ServeHTTP(w, r.WithContext(ctx))
	})
	call := func() runs.Confirmation {
		c := runs.Confirmation{
			ID: uuid.NewV7(), Kind: runs.ConfirmationPerson, State: runs.ConfirmationPending,
			Job:  chat.AnswerJob{AssistantID: uuid.NewV7(), ChannelID: uuid.NewV7(), ReplyID: uuid.NewV7(), RequestedBy: person},
			Call: runs.ToolCall{ID: "1", Name: "react", Input: map[string]any{"emoji": "👍"}}, CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour),
		}
		if err := store.Ask(t.Context(), c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	yes, no := call(), call()

	as = &other
	if list := decode[api.ProposalList](t, do(t, server, http.MethodGet, "/proposals", nil), http.StatusOK); len(list.Items) != 0 {
		t.Errorf("another person's list: %+v", list.Items)
	}
	as = &person
	list := decode[api.ProposalList](t, do(t, server, http.MethodGet, "/proposals?kind=toolCall", nil), http.StatusOK)
	if len(list.Items) != 2 || list.Items[0].Kind != "toolCall" || list.Items[0].MessageId == nil || list.Items[0].MessageId.String() != yes.Job.ReplyID.String() {
		t.Fatalf("the person's list: %+v", list.Items)
	}
	accept := "/proposals/" + yes.ID.String() + "/acceptance"
	if rec := do(t, server, http.MethodPost, accept, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("accepted without the call's hash: %d %s", rec.Code, rec.Body)
	}
	outcome := decode[api.ProposalOutcome](t, do(t, server, http.MethodPost, accept, edits(map[string]any{"callHash": yes.Call.Hash()})), http.StatusOK)
	if outcome.Details["state"] != "confirmed" {
		t.Errorf("accepted: %+v", outcome)
	}
	if rec := do(t, server, http.MethodPost, "/proposals/"+no.ID.String()+"/rejection", nil); rec.Code != http.StatusNoContent {
		t.Errorf("refused: %d %s", rec.Code, rec.Body)
	}
	if list := decode[api.ProposalList](t, do(t, server, http.MethodGet, "/proposals", nil), http.StatusOK); len(list.Items) != 0 {
		t.Errorf("after both: %+v", list.Items)
	}
}
