// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistanttool_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets/datasetstest"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets/internal/assistanttool"
)

type accounts struct{ *datasetstest.Harness }

func (accounts) PrincipalOf(_ context.Context, person, key uuid.UUID) (identity.Principal, error) {
	return identity.Principal{UserID: person, KeyID: key, Role: identity.RoleMember}, nil
}

// An assistant that answers where others read along uses a restricted
// data set only when all of them may read it, and a person outside
// chosen gets nothing of it anywhere.
func TestAnAssistantTellsNobodyWhatTheyMayNotRead(t *testing.T) {
	h := datasetstest.NewHarness(t)
	ada, adaID := h.Member()
	_, benID := h.Member()
	_, eveID := h.Member()
	_, bot := h.Member()
	_, agent := h.Member()
	room := func(name string, kind chat.Kind, people ...uuid.UUID) uuid.UUID {
		id := h.Channel(ada, name, kind).ID
		for _, person := range people {
			h.Joined(ada, id, person)
		}
		return id
	}
	all := room("all", chat.KindPrivate, benID, eveID)
	two, outside, open := room("two", chat.KindPrivate, benID, bot), room("outside", chat.KindPrivate, benID, agent), room("open", chat.KindPublic)
	chosen := h.DataSet(ada, all, datasetstest.Tickets(datasets.Settings{Audience: datasets.AudienceChosen, People: []uuid.UUID{adaID, benID}}))
	h.Write(ada, chosen.ID, map[string]any{"note": "secret"})
	plain := datasetstest.Tickets(datasets.Settings{})
	plain.Name = "For all"
	shared := h.DataSet(ada, all, plain)
	h.Write(ada, shared.ID, map[string]any{"note": "common"})
	call := caller(h, bot)
	read := func(id uuid.UUID) string { return `{"dataSetId":"` + id.String() + `"}` }
	for name, c := range map[string]struct {
		person, channel, id uuid.UUID
		want                string
	}{
		"ada before eve":              {adaID, all, chosen.ID, ""},
		"ada with ben alone":          {adaID, two, chosen.ID, "secret"},
		"ada where anyone may join":   {adaID, open, chosen.ID, ""},
		"ada before another agent":    {adaID, outside, chosen.ID, ""},
		"eve in the channel":          {eveID, all, chosen.ID, ""},
		"eve in no conversation":      {eveID, uuid.UUID{}, chosen.ID, ""},
		"ada, what the channel reads": {adaID, all, shared.ID, "common"},
		"the same with ben alone":     {adaID, two, shared.ID, "common"},
		"the same in the open":        {adaID, open, shared.ID, ""},
	} {
		text, err := call(c.person, c.channel, read(c.id))
		if c.want != "" {
			if err != nil || !strings.Contains(text, c.want) {
				t.Errorf("%s: %s %v", name, text, err)
			}
			continue
		}
		problem, ok := errors.AsType[*module.ToolProblem](err)
		if !ok || text != "" || strings.Contains(problem.Error(), "Open tickets") {
			t.Errorf("%s: %q %v", name, text, err)
		}
	}
	list, err := call(adaID, all, "{}")
	if err != nil || strings.Contains(list, "Open tickets") || !strings.Contains(list, "For all") {
		t.Errorf("the list where eve reads along: %s %v", list, err)
	}
	if _, err := call(adaID, all, `{"dataSetId":"x"}`); err == nil {
		t.Error("an id that is none")
	}
}

// caller calls the tool in bot's name, for a person in a channel.
func caller(h *datasetstest.Harness, bot uuid.UUID) func(person, channel uuid.UUID, input string) (string, error) {
	s := assistanttool.Source{DataSets: h.Service, Accounts: accounts{h}, Chat: h.Stack.Service}
	return func(person, channel uuid.UUID, input string) (string, error) {
		at := module.AssistantToolContext{PersonID: person, AssistantID: bot, ChannelID: channel}
		res, err := s.Call(h.T.Context(), at, assistanttool.Name, jsontext.Value(input))
		return res.Text, err
	}
}
