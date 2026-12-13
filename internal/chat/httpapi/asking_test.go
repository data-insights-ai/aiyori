// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"net/http"
	"testing"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// oneAssistant is chattest.Accounts with one assistant.
type oneAssistant struct {
	chattest.Accounts
	id uuid.UUID
}

func (o oneAssistant) Kinds(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error) {
	kinds, err := o.Accounts.Kinds(ctx, ids)
	if _, ok := kinds[o.id]; ok {
		kinds[o.id] = identity.KindAssistant
	}
	return kinds, err
}

// A posted message lists the assistants it did not ask; after adding one,
// askAssistant asks it.
func TestAPostSaysWhichAssistantItDidNotAskAndAskAssistantAsksIt(t *testing.T) {
	ada, bot := uuid.NewV7(), uuid.NewV7()
	c := newClient(t, oneAssistant{chattest.Accounts{ada: true, bot: true}, bot})
	c.as = ada
	general := decode[api.Channel](t, c.do(http.MethodPost, "/channels", map[string]string{"name": "general", "kind": "public"}))
	base := "/channels/" + general.Id.String()
	posted := decode[api.Message](t, c.do(http.MethodPost, base+"/messages", map[string]string{"markdown": "<@" + bot.String() + "> hi"}))
	want := api.NotAskedAssistant{AssistantId: types.UUID(bot), Reason: api.NotAskedAssistantReasonNotMember, Addable: true}
	if posted.NotAsked == nil || len(*posted.NotAsked) != 1 || (*posted.NotAsked)[0] != want {
		t.Fatalf("notAsked %+v", posted.NotAsked)
	}
	ask := "/messages/" + posted.Id.String() + "/answers"
	if rec := c.do(http.MethodPost, ask, map[string]string{"assistantId": bot.String()}); rec.Code != http.StatusConflict {
		t.Errorf("ask before adding: %d %s", rec.Code, rec.Body)
	}
	c.do(http.MethodPost, base+"/members", map[string]string{"userId": bot.String()})
	rec := c.do(http.MethodPost, ask, map[string]string{"assistantId": bot.String()})
	if rec.Code != http.StatusCreated {
		t.Fatalf("ask: %d %s", rec.Code, rec.Body)
	}
	reply := decode[api.Message](t, rec)
	if uuid.UUID(reply.AuthorId) != bot || reply.Answer == nil || reply.Answer.State != api.AnswerStateQueued || *reply.ThreadRootId != posted.Id {
		t.Errorf("reply %+v", reply)
	}
}

func TestNotesToSelfOverHTTP(t *testing.T) {
	ada := uuid.NewV7()
	c := newClient(t, chattest.Accounts{ada: true})
	c.as = ada
	notes := decode[api.Channel](t, c.do(http.MethodPost, "/direct-channels", map[string][]string{"userIds": {ada.String()}}))
	if notes.Kind != api.ChannelKindDirect || notes.DirectMembers == nil || len(*notes.DirectMembers) != 1 || uuid.UUID((*notes.DirectMembers)[0]) != ada {
		t.Errorf("notes %+v", notes)
	}
}

// A post names the answers it opened, and takes the hops an agent's
// message came through, up to a chain's length.
func TestAPostNamesItsAnswersAndTakesTheHops(t *testing.T) {
	ada, bot := uuid.NewV7(), uuid.NewV7()
	c := newClient(t, oneAssistant{chattest.Accounts{ada: true, bot: true}, bot})
	c.as = ada
	general := decode[api.Channel](t, c.do(http.MethodPost, "/channels", map[string]string{"name": "general", "kind": "public"}))
	base := "/channels/" + general.Id.String()
	c.do(http.MethodPost, base+"/members", map[string]string{"userId": bot.String()})
	posted := decode[api.Message](t, c.do(http.MethodPost, base+"/messages", map[string]any{"markdown": "<@" + bot.String() + "> hi", "agentHops": 2}))
	if posted.Answers == nil || len(*posted.Answers) != 1 {
		t.Fatalf("posted %+v", posted)
	}
	reply := decode[api.Message](t, c.do(http.MethodGet, "/messages/"+(*posted.Answers)[0].String(), nil))
	if uuid.UUID(reply.AuthorId) != bot || reply.Answer == nil {
		t.Errorf("answer %+v", reply)
	}
	if rec := c.do(http.MethodPost, base+"/messages", map[string]any{"markdown": "x", "agentHops": 4}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("too many hops: %d", rec.Code)
	}
}
