// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"context"
	"encoding/json/v2"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	idpeople "github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// namesake adds a member of general named name with a title.
func (r *remembering) namesake(name, title string) (context.Context, uuid.UUID) {
	r.t.Helper()
	u := identity.User{ID: uuid.NewV7(), Kind: identity.KindPerson, DisplayName: name, Role: identity.RoleMember, Handle: handle(uuid.NewV7())}
	if err := r.accounts.InsertUser(r.t.Context(), u); err != nil {
		r.t.Fatal(err)
	}
	if err := r.accounts.ChangeProfile(r.t.Context(), u.ID, idpeople.ProfileChange{Title: &title}, r.now); err != nil {
		r.t.Fatal(err)
	}
	if _, err := r.chats.AddMember(r.ada, r.general, u.ID); err != nil {
		r.t.Fatal(err)
	}
	return identity.WithPrincipal(r.t.Context(), identity.Principal{UserID: u.ID, Role: identity.RoleMember, SessionID: uuid.NewV7()}), u.ID
}

// listedPerson is an entry of the people part.
type listedPerson struct {
	Ref       string    `json:"ref"`
	Name      string    `json:"name"`
	Title     string    `json:"title"`
	LastWrote time.Time `json:"lastWrote"`
}

// peopleOf is the people part of c, its last, by ref.
func peopleOf(t *testing.T, c runs.Call) map[string]listedPerson {
	t.Helper()
	var p struct {
		People []listedPerson `json:"people"`
	}
	if err := json.Unmarshal([]byte(c.Messages[len(c.Messages)-1].Text), &p); err != nil {
		t.Fatalf("no people part: %v", err)
	}
	out := map[string]listedPerson{}
	for _, l := range p.People {
		out[l.Ref] = l
	}
	return out
}

// Two people of the same name are told apart: each message names its
// author by a ref of their own, a mention names its person by the same
// ref, and the people part lists both with their titles and who wrote. A
// proposal for one of them by ref gets her; the name alone, which both
// have, is refused and sets no owner.
func TestPeopleOfTheSameNameAreToldApart(t *testing.T) {
	r := newRemembering(t)
	design, designID := r.namesake("Susan", "Design")
	_, financeID := r.namesake("Susan", "Finance")
	designRef, financeRef := runs.RefOf(r.general, designID), runs.RefOf(r.general, financeID)
	if designRef == financeRef {
		t.Fatalf("both refs %s", designRef)
	}
	if _, err := r.chats.Post(design, r.general, chat.NewMessage{Markdown: "I can review the release notes."}); err != nil {
		t.Fatal(err)
	}
	j := r.ask(mention(r.helper.ID)+" "+mention(financeID)+" writes the budget; note that.", uuid.UUID{})
	calls := r.answerWith(j, runs.ToolCall{ID: "c1", Name: "propose_entries", Input: map[string]any{"entries": []any{
		map[string]any{"kind": "actionItem", "text": "Write the budget", "message": j.MessageID.String(), "owner": financeRef},
	}}}, runs.ToolCall{ID: "c2", Name: "propose_entries", Input: map[string]any{"entries": []any{
		map[string]any{"kind": "actionItem", "text": "Review the notes", "message": j.MessageID.String(), "owner": "Susan"},
	}}})
	prompt := promptOf(calls[0])
	if !strings.Contains(prompt, `"author":"`+designRef+`"`) || !strings.Contains(prompt, "<@"+financeRef+"> writes the budget") ||
		strings.Contains(prompt, financeID.String()) {
		t.Errorf("prompt %s", prompt)
	}
	people := peopleOf(t, calls[0])
	d, f := people[designRef], people[financeRef]
	if d.Name != "Susan" || d.Title != "Design" || d.LastWrote.IsZero() || f.Name != "Susan" || f.Title != "Finance" || !f.LastWrote.IsZero() {
		t.Errorf("people %+v", people)
	}
	results := calls[1].Turns[0].Results
	if results[0].IsError || !results[1].IsError || !strings.Contains(results[1].Content, "Several people have that name") {
		t.Fatalf("results %+v", results)
	}
	if got := r.proposals(); len(got) != 1 || got[0].OwnerID != financeID {
		t.Errorf("proposals %+v", got)
	}
}

// A name only written in plain text, which two people have, lists both
// for the model to tell apart, and sets no owner: the name is refused, and
// the entry without an owner waits for a person to set one.
func TestAPlainNameOfTwoPeopleSetsNoOwner(t *testing.T) {
	r := newRemembering(t)
	_, designID := r.namesake("Susan Park", "Design")
	_, financeID := r.namesake("Susan Miller", "Finance")
	j := r.ask(mention(r.helper.ID)+" Susan said she writes the budget; note that.", uuid.UUID{})
	calls := r.answerWith(j, runs.ToolCall{ID: "c1", Name: "propose_entries", Input: map[string]any{"entries": []any{
		map[string]any{"kind": "actionItem", "text": "Write the budget", "message": j.MessageID.String(), "owner": "Susan"},
	}}}, runs.ToolCall{ID: "c2", Name: "propose_entries", Input: map[string]any{"entries": []any{
		map[string]any{"kind": "actionItem", "text": "Write the budget", "message": j.MessageID.String()},
	}}})
	people := peopleOf(t, calls[0])
	if _, ok := people[runs.RefOf(r.general, designID)]; !ok {
		t.Errorf("Susan Park is not listed: %+v", people)
	}
	if _, ok := people[runs.RefOf(r.general, financeID)]; !ok {
		t.Errorf("Susan Miller is not listed: %+v", people)
	}
	if !strings.Contains(calls[0].System, "never guess who it means") {
		t.Error("the system prompt does not say a shared plain name is ambiguous")
	}
	if results := calls[1].Turns[0].Results; !results[0].IsError || results[1].IsError {
		t.Fatalf("results %+v", results)
	}
	if got := r.proposals(); len(got) != 1 || got[0].OwnerID != (uuid.UUID{}) {
		t.Errorf("proposals %+v", got)
	}
}

// The owner of an action item is a person of the directory: the
// assistant itself, by ref or id, and an id outside the directory are
// refused.
func TestOnlyAPersonOwnsAProposedActionItem(t *testing.T) {
	r := newRemembering(t)
	j := r.ask(mention(r.helper.ID)+" you write the budget; note that.", uuid.UUID{})
	propose := func(id, owner string) runs.ToolCall {
		return runs.ToolCall{ID: id, Name: "propose_entries", Input: map[string]any{"entries": []any{
			map[string]any{"kind": "actionItem", "text": "Write the budget", "message": j.MessageID.String(), "owner": owner},
		}}}
	}
	calls := r.answerWith(j, propose("c1", runs.RefOf(r.general, r.helper.ID)), propose("c2", r.helper.ID.String()), propose("c3", uuid.NewV7().String()))
	for i, res := range calls[1].Turns[0].Results {
		if !res.IsError {
			t.Errorf("owner %d was taken: %+v", i+1, res)
		}
	}
	if got := r.proposals(); len(got) != 0 {
		t.Errorf("proposals %+v", got)
	}
}

// A message that names 500 first names lists at most 50 people, the
// people it names by ref first, and the call stays within its budget,
// which a small one binds before the cap.
func TestThePeoplePartIsCappedAndWithinTheBudget(t *testing.T) {
	for budget, most := range map[int]int{3000: 49, 64000: 50} {
		if n := peopleListedWithin(t, budget); n > most || n < 2 || budget > 3000 && n != 50 {
			t.Errorf("a budget of %d lists %d people", budget, n)
		}
	}
}

// peopleListedWithin answers a message naming 500 first names on budget
// tokens and returns how many people the call lists; it fails when the
// call exceeds the budget or does not list the person mentioned.
func peopleListedWithin(t *testing.T, budget int) int {
	t.Helper()
	r := newRemembering(t)
	r.limits.ContextTokens = budget
	_, designID := r.namesake("Susan", "Design")
	names := make([]string, 500)
	for i := range names {
		names[i] = "Q" + string(rune('a'+i/26)) + string(rune('a'+i%26))
		u := identity.User{ID: uuid.NewV7(), Kind: identity.KindPerson, DisplayName: names[i] + " Person", Role: identity.RoleMember, Handle: handle(uuid.NewV7())}
		if err := r.accounts.InsertUser(r.t.Context(), u); err != nil {
			t.Fatal(err)
		}
	}
	for range 30 {
		if _, err := r.chats.Post(r.ada, r.general, chat.NewMessage{Markdown: chatter + " " + chatter + " " + chatter}); err != nil {
			t.Fatal(err)
		}
	}
	j := r.ask(mention(r.helper.ID)+" "+mention(designID)+" invite "+strings.Join(names, ", "), uuid.UUID{})
	_, replies := split(r.answerWith(j))
	c := replies[0]
	people := peopleOf(t, c)
	if _, ok := people[runs.RefOf(r.general, designID)]; !ok {
		t.Errorf("Susan, mentioned, is not among %d listed", len(people))
	}
	used := 0
	for _, m := range c.Messages {
		used += len([]rune(m.Text)) / 4
	}
	if used > r.limits.ContextTokens {
		t.Errorf("the call sends %d tokens of a budget of %d", used, r.limits.ContextTokens)
	}
	return len(people)
}
