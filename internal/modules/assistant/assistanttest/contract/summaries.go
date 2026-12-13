// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/summaries"
)

// summariesCases are what a summaries.Summaries holds of the
// conversations' summaries.
var summariesCases = cases{
	{"a summary is saved only over the one it extends, and dropped", savedSummaries},
	{"a person's summaries are listed by channel and deleted", personSummaries},
	{"a summary goes with a message it covers and when it expires", forgottenSummaries},
}

// summary is bot's summary of a channel's conversation through the
// messages, the oldest written at minute; of ada's direct conversation
// when ada is set.
func summary(bot, channel, ada uuid.UUID, minute int, messages ...uuid.UUID) summaries.Summary {
	return summaries.Summary{AssistantID: bot, ChannelID: channel, PersonID: ada, Text: "They agreed.",
		Through: messages[len(messages)-1], Messages: messages, OldestAt: at(minute), UpdatedAt: at(minute + 1)}
}

// save stores s over after, failing the test unless it saved.
func save(t *testing.T, s Stores, in summaries.Summary, after uuid.UUID) summaries.Summary {
	t.Helper()
	if !must(s.Summaries.SaveSummary(t.Context(), in, after))(t) {
		t.Fatalf("summary of %v not saved", in.SummaryKey)
	}
	return in
}

func summaryChannels(list []summaries.Summary) []uuid.UUID {
	out := make([]uuid.UUID, len(list))
	for i, s := range list {
		out[i] = s.ChannelID
	}
	return out
}

func savedSummaries(t *testing.T, s Stores) {
	ctx, bot, channel := t.Context(), settings(t, s, 1).AssistantID, uuid.NewV7()
	first, second, third := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	in := save(t, s, summary(bot, channel, uuid.UUID{}, 1, first), uuid.UUID{})
	if must(s.Summaries.SaveSummary(ctx, summary(bot, channel, uuid.UUID{}, 1, second), uuid.UUID{}))(t) {
		t.Error("a second first summary saved")
	}
	extended := summary(bot, channel, uuid.UUID{}, 1, first, second)
	extended.Text = "They agreed twice."
	save(t, s, extended, first)
	if must(s.Summaries.SaveSummary(ctx, summary(bot, channel, uuid.UUID{}, 1, first, third), first))(t) {
		t.Error("saved over a summary extended meanwhile")
	}
	got, found := must2(s.Summaries.Summary(ctx, in.SummaryKey))(t)
	if !found || got.Text != "They agreed twice." || got.Through != second || !equalIDs(got.Messages, first, second) || !got.OldestAt.Equal(at(1)) ||
		!got.UpdatedAt.Equal(at(2)) || got.PersonID != (uuid.UUID{}) {
		t.Errorf("the extended summary: %+v, %v", got, found)
	}
	thread := in.SummaryKey
	thread.ThreadRootID = uuid.NewV7()
	if _, found := must2(s.Summaries.Summary(ctx, thread))(t); found {
		t.Error("a thread's summary")
	}
	if err := s.Summaries.DropSummary(ctx, in.SummaryKey); err != nil {
		t.Fatal(err)
	}
	if _, found := must2(s.Summaries.Summary(ctx, in.SummaryKey))(t); found {
		t.Error("dropped")
	}
	save(t, s, summary(bot, channel, uuid.UUID{}, 1, third), uuid.UUID{})
}

func personSummaries(t *testing.T, s Stores) {
	ctx, ada := t.Context(), uuid.NewV7()
	channels := sorted(uuid.NewV7(), uuid.NewV7())
	direct, other := channels[0], channels[1]
	save(t, s, summary(settings(t, s, 1).AssistantID, other, ada, 1, uuid.NewV7()), uuid.UUID{})
	save(t, s, summary(settings(t, s, 1).AssistantID, direct, ada, 1, uuid.NewV7()), uuid.UUID{})
	save(t, s, summary(settings(t, s, 1).AssistantID, uuid.NewV7(), uuid.UUID{}, 1, uuid.NewV7()), uuid.UUID{})
	save(t, s, summary(settings(t, s, 1).AssistantID, uuid.NewV7(), uuid.NewV7(), 1, uuid.NewV7()), uuid.UUID{})
	if got := summaryChannels(must(s.Summaries.PersonSummaries(ctx, ada, uuid.UUID{}))(t)); !equalIDs(got, direct, other) {
		t.Errorf("ada's, by channel: %v", got)
	}
	if got := summaryChannels(must(s.Summaries.PersonSummaries(ctx, ada, other))(t)); !equalIDs(got, other) {
		t.Errorf("ada's of one conversation: %v", got)
	}
	if n := must(s.Summaries.DeletePersonSummaries(ctx, ada, other))(t); n != 1 {
		t.Errorf("one deleted: %d", n)
	}
	if n := must(s.Summaries.DeletePersonSummaries(ctx, ada, uuid.UUID{}))(t); n != 1 {
		t.Errorf("the rest of ada's: %d", n)
	}
	if got := must(s.Summaries.PersonSummaries(ctx, uuid.UUID{}, uuid.UUID{}))(t); len(got) != 0 {
		t.Errorf("nobody's are no one's: %+v", got)
	}
}

func forgottenSummaries(t *testing.T, s Stores) {
	ctx, bot, channel, message := t.Context(), settings(t, s, 1).AssistantID, uuid.NewV7(), uuid.NewV7()
	covering := save(t, s, summary(bot, channel, uuid.UUID{}, 5, uuid.NewV7(), message), uuid.UUID{})
	thread := summary(bot, channel, uuid.UUID{}, 5, message)
	thread.ThreadRootID = uuid.NewV7()
	save(t, s, thread, uuid.UUID{})
	kept := save(t, s, summary(settings(t, s, 1).AssistantID, channel, uuid.UUID{}, 5, uuid.NewV7()), uuid.UUID{})
	if n := must(s.Summaries.ForgetMessage(ctx, message))(t); n != 2 {
		t.Errorf("the summaries covering the message: %d", n)
	}
	if _, found := must2(s.Summaries.Summary(ctx, covering.SummaryKey))(t); found {
		t.Error("a summary covering it")
	}
	old := save(t, s, summary(settings(t, s, 1).AssistantID, channel, uuid.UUID{}, 1, uuid.NewV7()), uuid.UUID{})
	elsewhere := save(t, s, summary(settings(t, s, 1).AssistantID, uuid.NewV7(), uuid.UUID{}, 1, uuid.NewV7()), uuid.UUID{})
	if n := must(s.Summaries.ExpireSummaries(ctx, records.Expiry{Before: at(3), Channel: channel}))(t); n != 1 {
		t.Errorf("the channel's older than minute 3: %d", n)
	}
	if _, found := must2(s.Summaries.Summary(ctx, old.SummaryKey))(t); found {
		t.Error("an expired summary")
	}
	if n := must(s.Summaries.ExpireSummaries(ctx, records.Expiry{Before: at(3)}))(t); n != 1 {
		t.Errorf("every channel's older than minute 3: %d", n)
	}
	if _, found := must2(s.Summaries.Summary(ctx, elsewhere.SummaryKey))(t); found {
		t.Error("another channel's expired summary")
	}
	if _, found := must2(s.Summaries.Summary(ctx, kept.SummaryKey))(t); !found {
		t.Error("a newer summary")
	}
}
