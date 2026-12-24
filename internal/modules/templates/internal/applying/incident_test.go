// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying_test

import (
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

const stateQuestion = "What is the current state?"

// incident is an incident a member opened at eight with /incident, of the
// Incident companion applied with its example values.
type incident struct {
	*engineWorld
	bot, flow, member uuid.UUID
	// opened is its first message, which carries the button.
	opened chat.MessageView
}

func openIncident(t *testing.T) *incident {
	t.Helper()
	w := newEngineWorld(t)
	a := w.apply(applying.Request{TemplateID: "incident-companion", Version: 1, Assistant: newAssistant, Values: map[string]any{
		"channel": w.channel.String(), "opening": "Please write in this thread.", "question": stateQuestion, "button": "Resolved",
	}})
	in := &incident{engineWorld: w, bot: a.Parts[0].ID, flow: partOf(a, "workflow").ID, member: uuid.NewV7()}
	w.engine.People.Add(in.member, identity.KindPerson, false)
	w.engine.Chat.Join(w.channel, in.member, chat.RoleMember)
	asMember := identity.WithPrincipal(t.Context(), identity.Principal{UserID: in.member, Role: identity.RoleMember})
	if err := w.engine.Command(asMember, in.flow, "The shop is down"); err != nil {
		t.Fatal(err)
	}
	// Applied is a workflow that runs, never a draft that waits for a yes.
	flow, err := w.engine.Workflows.Get(w.asOwner(), in.flow)
	if err != nil || !flow.Enabled || flow.Proposal != nil {
		t.Fatalf("applied %+v %v", flow, err)
	}
	posted := w.engine.Chat.Posted()
	if len(posted) != 2 {
		t.Fatalf("at the command: %+v; want the incident and the first question", posted)
	}
	in.opened = posted[0]
	if in.opened.ChannelID != w.channel || in.opened.Interaction == nil || !strings.Contains(in.opened.Markdown, "The shop is down") ||
		!strings.Contains(in.opened.Markdown, "Please write in this thread.") {
		t.Fatalf("opened with %+v", in.opened)
	}
	return in
}

// asked is how often the thread was asked for the state.
func (in *incident) asked() int {
	n := 0
	for _, m := range in.engine.Chat.Posted() {
		if m.ThreadRootID == in.opened.ID && m.Markdown == stateQuestion {
			n++
		}
	}
	return n
}

func (in *incident) move(to time.Time) {
	in.t.Helper()
	if err := in.engine.Move(in.t.Context(), to); err != nil {
		in.t.Fatal(err)
	}
}

func (in *incident) run() workflows.Run {
	in.t.Helper()
	all, err := in.engine.Runs(in.t.Context(), in.flow)
	if err != nil || len(all) != 1 {
		in.t.Fatalf("runs %+v %v", all, err)
	}
	return all[0]
}

// answer answers the agent's n-th request, which must stand in the
// incident's thread, and returns what it was asked with.
func (in *incident) answer(n int, text string) wakes.Wake {
	in.t.Helper()
	all := in.engine.Chat.Wakes()
	if len(all) != n || all[n-1].AssistantID != in.bot || all[n-1].ThreadRootID != in.opened.ID {
		in.t.Fatalf("asked the agent %+v; want %d times, in the thread", all, n)
	}
	in.engine.Chat.CloseAnswer(all[n-1].ReplyID, text)
	if err := in.engine.AnswerChanged(in.t.Context(), all[n-1].ReplyID); err != nil {
		in.t.Fatal(err)
	}
	return all[n-1].Wake
}

// concludes answers the timeline and the draft: the draft becomes the
// incident's own document, and the timeline is told how the questions
// ended.
func (in *incident) concludes(endedBy string) {
	in.t.Helper()
	if told := in.answer(1, "08:00 The shop is down."); told.Material["steps.updates.endedBy"] != endedBy {
		in.t.Errorf("the timeline is told %+v; want that it ended by %s", told, endedBy)
	}
	if told := in.answer(2, "## Summary\n\nThe shop was down."); !strings.Contains(told.Instruction, "postmortem") {
		in.t.Errorf("the draft is told %+v", told)
	}
	wrote := in.engine.Written
	if len(wrote) != 1 || wrote[0].ChannelID != in.channel || wrote[0].Title != "Postmortem: The shop is down" ||
		!strings.Contains(wrote[0].Markdown, "The shop was down.") {
		in.t.Errorf("wrote %+v", wrote)
	}
	if r := in.run(); r.State != workflows.RunSucceeded {
		in.t.Errorf("the run %+v", r)
	}
}

// Someone presses the button: nobody is asked again, and the agent writes
// the timeline and the postmortem at once.
func TestAPressEndsTheIncidentsQuestions(t *testing.T) {
	in := openIncident(t)
	in.move(at(8, 29))
	if n := in.asked(); n != 1 {
		t.Errorf("asked %d times before the half hour", n)
	}
	in.move(at(8, 30))
	if n := in.asked(); n != 2 || len(in.engine.Chat.Wakes()) != 0 {
		t.Fatalf("asked %d times at half past eight, the agent %d", n, len(in.engine.Chat.Wakes()))
	}
	if err := in.engine.Press(t.Context(), in.opened.ID, in.member); err != nil {
		t.Fatal(err)
	}
	in.concludes("pressed")
	in.move(at(12, 0))
	if n := in.asked(); n != 2 {
		t.Errorf("asked %d times, also after the press", n)
	}
}

// Nobody presses: the questions end after eight hours, and the agent
// learns that time ended them.
func TestAnIncidentNobodyClosesEndsAfterEightHours(t *testing.T) {
	in := openIncident(t)
	for half := 1; half < 16; half++ {
		in.move(at(8, 0).Add(time.Duration(half) * 30 * time.Minute))
	}
	if n := in.asked(); n != 16 || len(in.engine.Chat.Wakes()) != 0 {
		t.Fatalf("asked %d times in eight hours, the agent %d", n, len(in.engine.Chat.Wakes()))
	}
	in.move(at(16, 0))
	if n := in.asked(); n != 16 {
		t.Errorf("asked %d times, also after eight hours", n)
	}
	in.concludes("time")
	for _, m := range in.engine.Chat.Posted() {
		if m.ID == in.opened.ID && !m.Interaction.Closed() {
			t.Error("the first message's button is still open, though nothing waits for it")
		}
	}
}

// The channel is archived during an incident: nobody is asked there again,
// the run ends and the workflow waits for its owner.
func TestAnArchivedChannelEndsTheIncident(t *testing.T) {
	in := openIncident(t)
	in.engine.Chat.Archive(in.channel)
	in.move(at(8, 30))
	in.move(at(9, 0))
	if n := in.asked(); n != 1 || len(in.engine.Chat.Wakes()) != 0 || len(in.engine.Written) != 0 {
		t.Errorf("after the archiving: asked %d times, the agent %d, wrote %+v", n, len(in.engine.Chat.Wakes()), in.engine.Written)
	}
	if r := in.run(); r.State != workflows.RunFailed || r.Error != workflows.ErrorPlaceLost {
		t.Errorf("the run %+v", r)
	}
	flow, err := in.engine.Workflows.Get(in.asOwner(), in.flow)
	if err != nil || flow.Acts() {
		t.Errorf("the workflow still runs: %+v %v", flow, err)
	}
}
