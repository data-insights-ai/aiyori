// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"net/http"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

func TestAPollOverHTTP(t *testing.T) {
	ada, bob := uuid.NewV7(), uuid.NewV7()
	c := newClient(t, chattest.Accounts{ada: true, bob: true})
	c.as = ada
	channel := decode[api.Channel](t, c.do(http.MethodPost, "/channels", map[string]string{"name": "plans", "kind": "public"}))
	base := "/channels/" + channel.Id.String()
	rec := c.do(http.MethodPost, base+"/messages", map[string]any{
		"markdown": "Where do we meet?", "poll": map[string]any{"options": []string{"Vienna", "Graz"}, "votes": "changeable"},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("post the poll: %d %s", rec.Code, rec.Body)
	}
	posted := decode[api.Message](t, rec)
	if posted.Interaction == nil || posted.Interaction.Poll == nil || len(posted.Interaction.Poll.Options) != 2 {
		t.Fatalf("posted %+v", posted.Interaction)
	}
	c.as = bob
	c.do(http.MethodPost, base+"/join", nil)
	answers := "/messages/" + posted.Id.String() + "/interaction/answers"
	vote := func(value string, replace bool) *api.Message {
		t.Helper()
		rec := c.do(http.MethodPost, answers, map[string]any{
			"action": "vote", "values": map[string]any{"choice": map[string]any{"selected": []string{value}}}, "replace": replace,
		})
		if rec.Code != http.StatusOK {
			t.Logf("vote %s: %d %s", value, rec.Code, rec.Body)
			return nil
		}
		return new(decode[api.Message](t, rec))
	}
	m := vote("1", false)
	if m == nil || m.Interaction.Poll.Voters != 1 || !slices.Equal(*m.Interaction.Poll.MyChoice, []string{"1"}) {
		t.Fatalf("vote: %+v", m)
	}
	if m.Interaction.CanAnswer || !m.Interaction.Poll.CanChange {
		t.Errorf("after the vote: canAnswer %v, canChange %v; want false, true", m.Interaction.CanAnswer, m.Interaction.Poll.CanChange)
	}
	second := map[string]any{"action": "vote", "values": map[string]any{"choice": map[string]any{"selected": []string{"2"}}}}
	if rec := c.do(http.MethodPost, answers, second); rec.Code != http.StatusConflict {
		t.Errorf("a second vote: %d, want 409", rec.Code)
	}
	m = vote("2", true)
	if m == nil || m.Interaction.Poll.Options[0].Votes != 0 || m.Interaction.Poll.Options[1].Votes != 1 {
		t.Errorf("replaced: %+v", m)
	}
	// Bob is no sender, yet reads the open ballots.
	list := decode[api.InteractionAnswerList](t, c.do(http.MethodGet, answers, nil))
	if len(list.Items) != 1 || uuid.UUID(list.Items[0].UserId) != bob {
		t.Errorf("votes %+v", list.Items)
	}
	c.as = ada
	if rec := c.do(http.MethodPatch, "/messages/"+posted.Id.String()+"/interaction", map[string]any{"closed": true}); rec.Code != http.StatusOK {
		t.Errorf("close: %d %s", rec.Code, rec.Body)
	}
}

func TestAnAnonymousVoteOverHTTPIsKeptForNoRetry(t *testing.T) {
	ada, bob := uuid.NewV7(), uuid.NewV7()
	c := newClient(t, chattest.Accounts{ada: true, bob: true})
	// What the idempotency route does: room to mark the answer unkept.
	var unkept []bool
	inner := c.handler
	c.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := api.WithUnkept(r.Context())
		inner.ServeHTTP(w, r.WithContext(ctx))
		unkept = append(unkept, api.IsUnkept(ctx))
	})
	c.as = ada
	channel := decode[api.Channel](t, c.do(http.MethodPost, "/channels", map[string]string{"name": "plans", "kind": "public"}))
	base := "/channels/" + channel.Id.String()
	posted := decode[api.Message](t, c.do(http.MethodPost, base+"/messages", map[string]any{
		"markdown": "Who leads?", "poll": map[string]any{"options": []string{"Ada", "Bob"}, "ballot": "anonymous"},
	}))
	if p := posted.Interaction.Poll; p.Ballot != api.PollBallotAnonymous || p.Linkable == nil || !*p.Linkable || p.Voted {
		t.Fatalf("posted %+v", p)
	}
	c.as = bob
	c.do(http.MethodPost, base+"/join", nil)
	answers := "/messages/" + posted.Id.String() + "/interaction/answers"
	unkept = nil
	rec := c.do(http.MethodPost, answers, map[string]any{"action": "vote", "values": map[string]any{"choice": map[string]any{"selected": []string{"2"}}}})
	if rec.Code != http.StatusOK {
		t.Fatalf("vote: %d %s", rec.Code, rec.Body)
	}
	m := decode[api.Message](t, rec)
	if p := m.Interaction.Poll; !p.Voted || p.MyChoice != nil || p.CountsShown || m.Interaction.MyAnswer != nil || m.Interaction.LastAnswer != nil {
		t.Errorf("bob's vote shows %+v, %+v", p, m.Interaction)
	}
	if !slices.Equal(unkept, []bool{true}) {
		t.Errorf("the vote's answer kept for a retry: %v", unkept)
	}
	c.as = ada
	if rec := c.do(http.MethodGet, answers, nil); rec.Code != http.StatusForbidden {
		t.Errorf("the sender lists the votes: %d, want 403", rec.Code)
	}
}
