// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/rules"
)

// eventRulesCases are what a rules.Store holds of the channels' event
// rules, what they fired on and the answers they opened.
var eventRulesCases = cases{
	{"a rule is stored, one name per channel, within the channel's limit", storedRules},
	{"a rule is changed only as it was read, and deleted", changedRules},
	{"the active and follow-up rules are listed", activeRules},
	{"a rule fires once on a subject until unfired", firedRules},
	{"a person's rules are listed and erased, a visitor's deleted", peoplesRules},
	{"a channel's rules open at most limit answers since a time", ruleRuns},
}

var ruleEvent = assistant.Event{Type: assistant.EventRuleUpdated}

// rule is a message rule of channel named name, made at minute.
func rule(channel uuid.UUID, name string, minute int) rules.Rule {
	return rules.Rule{ID: uuid.NewV7(), ChannelID: channel, AssistantID: uuid.NewV7(), Name: name, Kind: rules.KindMessage, Words: []string{"invoice"},
		Instruction: "Summarize it.", CreatedBy: uuid.NewV7(), CreatedAt: at(minute), UpdatedAt: at(minute)}
}

// followUp is a follow-up rule of kind of channel named name, made at
// minute.
func followUp(channel uuid.UUID, kind rules.Kind, name string, minute int) rules.Rule {
	r := rule(channel, name, minute)
	r.Kind, r.Words, r.Instruction, r.AfterMinutes = kind, []string{}, "", 60
	return r
}

// insertRule stores r.
func insertRule(t *testing.T, s Stores, r rules.Rule) rules.Rule {
	t.Helper()
	if err := s.EventRules.InsertRule(t.Context(), r, 10, ruleEvent); err != nil {
		t.Fatal(err)
	}
	return r
}

func ruleIDs(list []rules.Rule) []uuid.UUID {
	out := make([]uuid.UUID, len(list))
	for i, r := range list {
		out[i] = r.ID
	}
	return out
}

func storedRules(t *testing.T, s Stores) {
	ctx, channel := t.Context(), uuid.NewV7()
	late := insertRule(t, s, rule(channel, "late", 5))
	in := rule(channel, "early", 1)
	in.SenderID, in.Pattern = uuid.NewV7(), "INV-[0-9]+"
	insertRule(t, s, in)
	got := must(s.EventRules.Rule(ctx, in.ID))(t)
	if got.ChannelID != channel || got.AssistantID != in.AssistantID || got.Name != "early" || got.Kind != rules.KindMessage ||
		!slices.Equal(got.Words, in.Words) || got.Pattern != in.Pattern || got.SenderID != in.SenderID || got.Instruction != in.Instruction ||
		got.Paused || got.CreatedBy != in.CreatedBy || !got.CreatedAt.Equal(at(1)) || !got.UpdatedAt.Equal(at(1)) {
		t.Errorf("stored: %+v", got)
	}
	if got := ruleIDs(must(s.EventRules.RulesOf(ctx, channel))(t)); !equalIDs(got, in.ID, late.ID) {
		t.Errorf("the channel's, oldest first: %v", got)
	}
	if err := s.EventRules.InsertRule(ctx, rule(channel, "early", 6), 10, ruleEvent); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("the name again: %v", err)
	}
	if err := s.EventRules.InsertRule(ctx, rule(channel, "third", 6), 2, ruleEvent); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("past the channel's limit: %v", err)
	}
	insertRule(t, s, rule(uuid.NewV7(), "early", 6))
	if _, err := s.EventRules.Rule(ctx, uuid.NewV7()); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("an unknown rule: %v", err)
	}
}

func changedRules(t *testing.T, s Stores) {
	ctx, channel := t.Context(), uuid.NewV7()
	in := insertRule(t, s, rule(channel, "invoices", 1))
	insertRule(t, s, rule(channel, "taken", 1))
	changed := in
	changed.Name, changed.Words, changed.Instruction, changed.Paused, changed.UpdatedAt = "bills", []string{"bill"}, "List them.", true, at(2)
	changed.Kind, changed.ChannelID = rules.KindFile, uuid.NewV7()
	if err := s.EventRules.UpdateRule(ctx, changed, at(1), ruleEvent); err != nil {
		t.Fatal(err)
	}
	got := must(s.EventRules.Rule(ctx, in.ID))(t)
	if got.Name != "bills" || !slices.Equal(got.Words, []string{"bill"}) || got.Instruction != "List them." || !got.Paused || !got.UpdatedAt.Equal(at(2)) ||
		got.Kind != rules.KindMessage || got.ChannelID != channel {
		t.Errorf("changed, its kind and channel kept: %+v", got)
	}
	stale := changed
	stale.Name, stale.UpdatedAt = "stale", at(3)
	if err := s.EventRules.UpdateRule(ctx, stale, at(1), ruleEvent); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("a change of the rule as read before: %v", err)
	}
	taken := changed
	taken.Name, taken.UpdatedAt, taken.ChannelID = "taken", at(3), channel
	if err := s.EventRules.UpdateRule(ctx, taken, at(2), ruleEvent); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("renamed to a taken name: %v", err)
	}
	if err := s.EventRules.DeleteRule(ctx, in.ID, ruleEvent); err != nil {
		t.Fatal(err)
	}
	if err := s.EventRules.DeleteRule(ctx, in.ID, ruleEvent); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("deleted again: %v", err)
	}
}

func activeRules(t *testing.T, s Stores) {
	ctx, channel := t.Context(), uuid.NewV7()
	message := insertRule(t, s, rule(channel, "message", 3))
	file := rule(channel, "file", 1)
	file.Kind = rules.KindFile
	insertRule(t, s, file)
	paused := rule(channel, "paused", 2)
	paused.Paused = true
	insertRule(t, s, paused)
	question := insertRule(t, s, followUp(channel, rules.KindQuestion, "question", 4))
	item := insertRule(t, s, followUp(uuid.NewV7(), rules.KindActionItem, "item", 5))
	pausedFollowUp := followUp(channel, rules.KindQuestion, "paused question", 6)
	pausedFollowUp.Paused = true
	insertRule(t, s, pausedFollowUp)
	if got := ruleIDs(must(s.EventRules.ActiveRules(ctx, channel, []rules.Kind{rules.KindMessage, rules.KindFile}))(t)); !equalIDs(got, file.ID, message.ID) {
		t.Errorf("the channel's message and file rules not paused: %v", got)
	}
	if got := ruleIDs(must(s.EventRules.FollowUpRules(ctx, uuid.UUID{}, 10))(t)); !equalIDs(got, question.ID, item.ID) {
		t.Errorf("the follow-up rules by id: %v", got)
	}
	if got := ruleIDs(must(s.EventRules.FollowUpRules(ctx, question.ID, 10))(t)); !equalIDs(got, item.ID) {
		t.Errorf("after the first: %v", got)
	}
	if got := ruleIDs(must(s.EventRules.FollowUpRules(ctx, uuid.UUID{}, 1))(t)); !equalIDs(got, question.ID) {
		t.Errorf("at most one: %v", got)
	}
}

func firedRules(t *testing.T, s Stores) {
	ctx := t.Context()
	r, subject := insertRule(t, s, rule(uuid.NewV7(), "fires", 1)), uuid.NewV7()
	if !must(s.EventRules.Fire(ctx, r.ID, subject, at(2)))(t) {
		t.Fatal("not fired")
	}
	if must(s.EventRules.Fire(ctx, r.ID, subject, at(3)))(t) {
		t.Error("fired twice")
	}
	if !must(s.EventRules.Fire(ctx, r.ID, uuid.NewV7(), at(3)))(t) {
		t.Error("another subject")
	}
	if err := s.EventRules.Unfire(ctx, r.ID, subject); err != nil {
		t.Fatal(err)
	}
	if !must(s.EventRules.Fire(ctx, r.ID, subject, at(4)))(t) {
		t.Error("unfired, it fires again")
	}
}

func peoplesRules(t *testing.T, s Stores) {
	ctx, ada, channel := t.Context(), uuid.NewV7(), uuid.NewV7()
	created := rule(channel, "created", 1)
	created.CreatedBy = ada
	insertRule(t, s, created)
	named := rule(channel, "named", 2)
	named.SenderID = ada
	insertRule(t, s, named)
	other := insertRule(t, s, rule(channel, "other", 3))
	if got := ruleIDs(must(s.EventRules.RulesOfPerson(ctx, ada))(t)); !equalIDs(got, created.ID, named.ID) {
		t.Errorf("ada's: %v", got)
	}
	if !must(s.EventRules.Fire(ctx, other.ID, ada, at(4)))(t) {
		t.Fatal("not fired")
	}
	if err := s.EventRules.ErasePerson(ctx, ada); err != nil {
		t.Fatal(err)
	}
	if _, err := s.EventRules.Rule(ctx, named.ID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("a rule naming ada as sender: %v", err)
	}
	if got := must(s.EventRules.Rule(ctx, created.ID))(t); got.CreatedBy != (uuid.UUID{}) {
		t.Errorf("a rule ada created names no creator: %+v", got)
	}
	if !must(s.EventRules.Fire(ctx, other.ID, ada, at(5)))(t) {
		t.Error("a firing on ada stays")
	}
	visitor := uuid.NewV7()
	mine := rule(uuid.NewV7(), "mine", 6)
	mine.CreatedBy = visitor
	insertRule(t, s, mine)
	if got := ruleIDs(must(s.EventRules.VisitorRules(ctx, visitor, []uuid.UUID{channel}))(t)); !equalIDs(got, created.ID, other.ID, mine.ID) {
		t.Errorf("a visitor's and its channel's: %v", got)
	}
	if err := s.EventRules.DeleteRules(ctx, []uuid.UUID{mine.ID, other.ID}, []assistant.Event{ruleEvent}); err != nil {
		t.Fatal(err)
	}
	if got := ruleIDs(must(s.EventRules.RulesOf(ctx, channel))(t)); !equalIDs(got, created.ID) {
		t.Errorf("left: %v", got)
	}
}

func ruleRuns(t *testing.T, s Stores) {
	ctx, channel := t.Context(), uuid.NewV7()
	for minute := 1; minute <= 2; minute++ {
		if !must(s.EventRules.TakeRun(ctx, channel, at(minute), at(0), 2))(t) {
			t.Fatalf("run %d not taken", minute)
		}
	}
	if must(s.EventRules.TakeRun(ctx, channel, at(3), at(0), 2))(t) {
		t.Error("a third run since minute 0")
	}
	if !must(s.EventRules.TakeRun(ctx, uuid.NewV7(), at(3), at(0), 2))(t) {
		t.Error("another channel's")
	}
	if !must(s.EventRules.TakeRun(ctx, channel, at(4), at(1), 2))(t) {
		t.Error("one since minute 1")
	}
	if err := s.EventRules.PruneRuns(ctx, at(4)); err != nil {
		t.Fatal(err)
	}
	if !must(s.EventRules.TakeRun(ctx, channel, at(5), at(0), 2))(t) || !must(s.EventRules.TakeRun(ctx, channel, at(6), at(0), 2))(t) {
		t.Error("the pruned runs count no more")
	}
}
