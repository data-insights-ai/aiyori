// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Confirmations keep the calls that wait for a person: the work role asks,
// expires, takes and prunes them, the api lists and decides them.
type Confirmations interface {
	runs.Confirmations
	PendingConfirmations(ctx context.Context, personID uuid.UUID, t time.Time) ([]runs.Confirmation, error)
	Confirmation(ctx context.Context, id uuid.UUID) (runs.Confirmation, error)
	Decide(ctx context.Context, c runs.Confirmation, state runs.ConfirmationState, readGranted bool, at time.Time) (bool, error)
	Spend(ctx context.Context, id uuid.UUID, t time.Time) (bool, error)
	ConfirmationsBy(ctx context.Context, personID uuid.UUID) ([]runs.Confirmation, error)
	ErasePerson(ctx context.Context, personID uuid.UUID, t time.Time) error
}

// confirmationsCases are what the confirmations' store holds of the
// calls that wait.
var confirmationsCases = cases{
	{"a confirmation is asked in place of its reply's pending one", askedConfirmations},
	{"a person's pending confirmations are listed oldest first", pendingConfirmations},
	{"a confirmation is decided once, on the row the person saw, and taken once", decidedConfirmations},
	{"a person's yes names them and is spent once", spentConfirmations},
	{"an unanswered confirmation expires once", expiredConfirmations},
	{"the old confirmations are pruned and a decided one's rounds dropped", prunedConfirmations},
	{"an erased person's decided confirmations go and the pending end", erasedConfirmations},
}

// confirmation is ada's call asked at minute that waits until until in
// a reply of a channel.
func confirmation(ada uuid.UUID, minute, until int) runs.Confirmation {
	return runs.Confirmation{
		ID: uuid.NewV7(), Kind: runs.ConfirmationPerson,
		Job: chat.AnswerJob{ReplyID: uuid.NewV7(), MessageID: uuid.NewV7(), ChannelID: uuid.NewV7(), AssistantID: uuid.NewV7(), RequestedBy: ada,
			KeyID: uuid.NewV7(), Asked: chat.AskedByMention},
		Call:   runs.ToolCall{ID: "call-1", Name: "mail_send", Input: map[string]any{"to": "ann@example.com"}},
		Turns:  []runs.Turn{{Text: "Sending."}},
		Target: "mail:ann@example.com", HookID: uuid.NewV7(), State: runs.ConfirmationPending,
		Ask:       runs.Ask{Reason: "Mail leaves the organization."},
		CreatedAt: at(minute), ExpiresAt: at(until),
	}
}

// ask stores c.
func ask(t *testing.T, s Stores, c runs.Confirmation) runs.Confirmation {
	t.Helper()
	if err := s.Confirmations.Ask(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	return c
}

func confirmationIDs(list []runs.Confirmation) []uuid.UUID {
	out := make([]uuid.UUID, len(list))
	for i, c := range list {
		out[i] = c.ID
	}
	return out
}

func askedConfirmations(t *testing.T, s Stores) {
	ctx, ada := t.Context(), uuid.NewV7()
	first := ask(t, s, confirmation(ada, 1, 30))
	got := must(s.Confirmations.Confirmation(ctx, first.ID))(t)
	if got.Kind != runs.ConfirmationPerson || got.State != runs.ConfirmationPending || got.Target != first.Target || got.HookID != first.HookID ||
		got.Job.ReplyID != first.Job.ReplyID || got.Job.ChannelID != first.Job.ChannelID || got.Job.RequestedBy != ada ||
		got.Job.KeyID != first.Job.KeyID || got.Job.Asked != chat.AskedByMention ||
		got.Call.Name != "mail_send" || got.Call.Input["to"] != "ann@example.com" || len(got.Turns) != 1 || got.Turns[0].Text != "Sending." ||
		got.Ask.Reason != first.Ask.Reason || !got.CreatedAt.Equal(at(1)) || !got.ExpiresAt.Equal(at(30)) || got.DecidedAt != nil || got.ResumedBy != "" {
		t.Errorf("asked: %+v", got)
	}
	second := confirmation(ada, 2, 30)
	second.Job = first.Job
	ask(t, s, second)
	if got := must(s.Confirmations.Latest(ctx, first.Job.ReplyID))(t); got.ID != second.ID {
		t.Errorf("the reply's latest: %v", got.ID)
	}
	superseded := must(s.Confirmations.Confirmation(ctx, first.ID))(t)
	if superseded.State != runs.ConfirmationExpired || superseded.DecidedAt == nil || !superseded.DecidedAt.Equal(at(2)) || len(superseded.Turns) != 0 {
		t.Errorf("the one before ends, without its rounds: %+v", superseded)
	}
	if _, err := s.Confirmations.Latest(ctx, uuid.NewV7()); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("an unknown reply's: %v", err)
	}
	if _, err := s.Confirmations.Confirmation(ctx, uuid.NewV7()); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("an unknown confirmation: %v", err)
	}
}

func pendingConfirmations(t *testing.T, s Stores) {
	ctx, ada := t.Context(), uuid.NewV7()
	late := ask(t, s, confirmation(ada, 5, 30))
	early := ask(t, s, confirmation(ada, 1, 30))
	ask(t, s, confirmation(ada, 2, 10))
	sandbox := confirmation(ada, 3, 30)
	sandbox.Kind = runs.ConfirmationSandbox
	ask(t, s, sandbox)
	ask(t, s, confirmation(uuid.NewV7(), 1, 30))
	if got := confirmationIDs(must(s.Confirmations.PendingConfirmations(ctx, ada, at(10)))(t)); !equalIDs(got, early.ID, late.ID) {
		t.Errorf("ada's at minute 10, no sandbox's: %v", got)
	}
	if got := must(s.Confirmations.ConfirmationsBy(ctx, ada))(t); len(got) != 4 || got[0].ID != early.ID || got[3].ID != late.ID {
		t.Errorf("every one ada was asked for, oldest first: %v", confirmationIDs(got))
	}
}

func decidedConfirmations(t *testing.T, s Stores) {
	ctx := t.Context()
	c := confirmation(uuid.NewV7(), 1, 30)
	c.ReadsChannel = true
	ask(t, s, c)
	if must(s.Confirmations.Take(ctx, c.ID, runs.ResumedByDecision, at(2)))(t) {
		t.Error("a pending confirmation taken")
	}
	for name, change := range map[string]func(*runs.Confirmation){
		"call":       func(o *runs.Confirmation) { o.Call.Input = map[string]any{"to": "eve@example.com"} },
		"reply":      func(o *runs.Confirmation) { o.Job.ReplyID = uuid.NewV7() },
		"channel":    func(o *runs.Confirmation) { o.Job.ChannelID = uuid.NewV7() },
		"asker":      func(o *runs.Confirmation) { o.Job.RequestedBy = uuid.NewV7() },
		"created at": func(o *runs.Confirmation) { o.CreatedAt = at(9) },
	} {
		other := c
		change(&other)
		if must(s.Confirmations.Decide(ctx, other, runs.ConfirmationConfirmed, false, at(2)))(t) {
			t.Errorf("decided on another %s than the person saw", name)
		}
	}
	c.Answer = "Yes."
	if !must(s.Confirmations.Decide(ctx, c, runs.ConfirmationConfirmed, true, at(3)))(t) {
		t.Fatal("not decided")
	}
	if must(s.Confirmations.Decide(ctx, c, runs.ConfirmationRefused, false, at(4)))(t) {
		t.Error("decided twice")
	}
	got := must(s.Confirmations.Confirmation(ctx, c.ID))(t)
	if got.State != runs.ConfirmationConfirmed || got.DecidedAt == nil || !got.DecidedAt.Equal(at(3)) ||
		!got.ReadGranted || got.Answer != "Yes." || len(got.Turns) != 1 {
		t.Errorf("decided: %+v", got)
	}
	if !must(s.Confirmations.Take(ctx, c.ID, runs.ResumedByDecision, at(4)))(t) {
		t.Fatal("not taken")
	}
	if must(s.Confirmations.Take(ctx, c.ID, runs.ResumedByRetry, at(5)))(t) {
		t.Error("taken twice")
	}
	if got := must(s.Confirmations.Confirmation(ctx, c.ID))(t); got.ResumedBy != runs.ResumedByDecision || len(got.Turns) != 0 {
		t.Errorf("taken, its rounds with the job: %+v", got)
	}
}

func expiredConfirmations(t *testing.T, s Stores) {
	ctx := t.Context()
	late := ask(t, s, confirmation(uuid.NewV7(), 1, 20))
	early := ask(t, s, confirmation(uuid.NewV7(), 2, 10))
	ask(t, s, confirmation(uuid.NewV7(), 3, 40))
	if got := confirmationIDs(must(s.Confirmations.Expired(ctx, at(30), 10))(t)); !equalIDs(got, early.ID, late.ID) {
		t.Errorf("ended by minute 30, the earliest end first: %v", got)
	}
	if got := confirmationIDs(must(s.Confirmations.Expired(ctx, at(30), 1))(t)); !equalIDs(got, early.ID) {
		t.Errorf("one: %v", got)
	}
	if !must(s.Confirmations.Expire(ctx, early.ID, at(31)))(t) {
		t.Fatal("not expired")
	}
	if must(s.Confirmations.Expire(ctx, early.ID, at(32)))(t) {
		t.Error("expired twice")
	}
	if must(s.Confirmations.Expire(ctx, uuid.NewV7(), at(32)))(t) {
		t.Error("an unknown confirmation expired")
	}
	got := must(s.Confirmations.Confirmation(ctx, early.ID))(t)
	if got.State != runs.ConfirmationExpired || !got.DecidedAt.Equal(at(31)) || len(got.Turns) != 0 {
		t.Errorf("expired: %+v", got)
	}
	if got := confirmationIDs(must(s.Confirmations.Expired(ctx, at(30), 10))(t)); !equalIDs(got, late.ID) {
		t.Errorf("ended and pending after: %v", got)
	}
}

func prunedConfirmations(t *testing.T, s Stores) {
	ctx := t.Context()
	old, pending := ask(t, s, confirmation(uuid.NewV7(), 1, 50)), ask(t, s, confirmation(uuid.NewV7(), 1, 50))
	decided := ask(t, s, confirmation(uuid.NewV7(), 5, 50))
	if !must(s.Confirmations.Expire(ctx, old.ID, at(2)))(t) || !must(s.Confirmations.Decide(ctx, decided, runs.ConfirmationRefused, false, at(6)))(t) {
		t.Fatal("not settled")
	}
	if err := s.Confirmations.Prune(ctx, at(3), at(7)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Confirmations.Confirmation(ctx, old.ID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("an old settled confirmation: %v", err)
	}
	if got := must(s.Confirmations.Confirmation(ctx, pending.ID))(t); len(got.Turns) != 1 {
		t.Errorf("an old pending one stays whole: %+v", got)
	}
	if got := must(s.Confirmations.Confirmation(ctx, decided.ID))(t); got.State != runs.ConfirmationRefused || len(got.Turns) != 0 {
		t.Errorf("a decided one keeps no rounds: %+v", got)
	}
}

func erasedConfirmations(t *testing.T, s Stores) {
	ctx, ada := t.Context(), uuid.NewV7()
	pending, decided := ask(t, s, confirmation(ada, 1, 50)), ask(t, s, confirmation(ada, 2, 50))
	other := ask(t, s, confirmation(uuid.NewV7(), 1, 50))
	if !must(s.Confirmations.Decide(ctx, decided, runs.ConfirmationConfirmed, false, at(3)))(t) {
		t.Fatal("not decided")
	}
	if err := s.Confirmations.ErasePerson(ctx, ada, at(10)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Confirmations.Confirmation(ctx, decided.ID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("a decided one: %v", err)
	}
	got := must(s.Confirmations.Confirmation(ctx, pending.ID))(t)
	if got.State != runs.ConfirmationPending || !got.ExpiresAt.Equal(at(10)) ||
		got.Job.RequestedBy != (uuid.UUID{}) || got.Job.KeyID != (uuid.UUID{}) || len(got.Turns) != 0 {
		t.Errorf("a pending one ends now and names nobody: %+v", got)
	}
	if got := must(s.Confirmations.Confirmation(ctx, other.ID))(t); got.Job.RequestedBy != other.Job.RequestedBy {
		t.Errorf("another person's: %+v", got)
	}
}

func spentConfirmations(t *testing.T, s Stores) {
	ctx := t.Context()
	refused, confirmed := confirmation(uuid.NewV7(), 1, 30), confirmation(uuid.NewV7(), 1, 30)
	ask(t, s, refused)
	ask(t, s, confirmed)
	if must(s.Confirmations.Spend(ctx, confirmed.ID, at(2)))(t) {
		t.Error("a pending confirmation spent")
	}
	if !must(s.Confirmations.Decide(ctx, refused, runs.ConfirmationRefused, false, at(2)))(t) ||
		!must(s.Confirmations.Decide(ctx, confirmed, runs.ConfirmationConfirmed, false, at(2)))(t) {
		t.Fatal("not decided")
	}
	if got := must(s.Confirmations.Confirmation(ctx, refused.ID))(t); got.ConfirmedBy != (uuid.UUID{}) || must(s.Confirmations.Spend(ctx, refused.ID, at(3)))(t) {
		t.Errorf("a refusal names %v or is spent", got.ConfirmedBy)
	}
	if got := must(s.Confirmations.Confirmation(ctx, confirmed.ID))(t); got.ConfirmedBy != confirmed.Job.RequestedBy {
		t.Errorf("the yes names %v", got.ConfirmedBy)
	}
	for i, want := range []bool{true, false} {
		if must(s.Confirmations.Spend(ctx, confirmed.ID, at(3)))(t) != want {
			t.Errorf("spend %d: want %v", i, want)
		}
	}
}
