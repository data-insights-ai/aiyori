// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package polls_test

import (
	"context"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// epoch is the delivery service at one epoch.
type epoch int64

func (e epoch) Admits(ctx context.Context, _ uuid.UUID, at int64, then func(context.Context, int32) error) error {
	if at != int64(e) {
		return chat.ErrStaleEpoch
	}
	return then(ctx, 0)
}

// encryptedOn is a workspace whose admins turned encrypted channels on.
type encryptedOn struct{}

func (encryptedOn) Workspace(context.Context) (identity.Workspace, error) {
	return identity.Workspace{ChannelCreation: identity.WhoEveryone, EncryptedChannels: true}, nil
}

// sealedHarness is an encrypted channel of ada (its owner), bob and cyd,
// with the delivery service at epoch 3.
type sealedHarness struct {
	*chattest.Stack
	polls         *polls.Service
	ada, bob, cyd context.Context
	adaID, bobID  uuid.UUID
	channel       uuid.UUID
}

const current = 3

func newSealed(t *testing.T) *sealedHarness {
	h := &sealedHarness{Stack: chattest.NewStack(t, chat.WithWorkspace(encryptedOn{}))}
	h.Service.SetEpochs(epoch(current))
	h.polls = polls.New(h.Service, h.Store)
	h.ada, h.adaID = h.Member()
	h.bob, h.bobID = h.Member()
	var cydID uuid.UUID
	h.cyd, cydID = h.Member()
	c, err := h.Channels.CreateChannel(h.ada, channels.NewChannel{Name: "vault", Kind: chat.KindPrivate, Encrypted: true})
	if err != nil {
		t.Fatal(err)
	}
	h.channel = c.ID
	for _, id := range []uuid.UUID{h.bobID, cydID} {
		if _, err := h.Channels.AddMember(h.ada, c.ID, id); err != nil {
			t.Fatal(err)
		}
	}
	return h
}

// sealed is base64 of text, as ciphertext stands in the tests.
func sealed(text string) string { return base64.StdEncoding.EncodeToString([]byte(text)) }

// post posts a sealed poll with p as ctx.
func (h *sealedHarness) post(ctx context.Context, p chat.NewSealedPoll) (chat.MessageView, error) {
	return h.Messages.Post(ctx, h.channel, chat.NewMessage{
		Sealed: &chat.Sealed{Ciphertext: sealed("question and options"), Epoch: current}, SealedPoll: &p,
	})
}

func (h *sealedHarness) poll(p chat.NewSealedPoll) chat.MessageView {
	h.T.Helper()
	m, err := h.post(h.ada, p)
	if err != nil {
		h.T.Fatalf("post the sealed poll: %v", err)
	}
	return m
}

func (h *sealedHarness) cast(ctx context.Context, m chat.MessageView, ballot string, replace bool) (chat.MessageView, error) {
	return h.polls.CastSealedBallot(ctx, m.ID, chat.SealedVoting{Ciphertext: sealed(ballot), Epoch: current, Replace: replace})
}

// ballots are the poll's ballots as a reader lists them, opened.
func (h *sealedHarness) ballots(m chat.MessageView) []string {
	h.T.Helper()
	page, err := h.polls.SealedBallots(h.cyd, m.ID, uuid.UUID{}, 50)
	if err != nil {
		h.T.Fatalf("list the ballots: %v", err)
	}
	var out []string
	for _, b := range page.Items {
		raw, _ := base64.StdEncoding.DecodeString(b.Ciphertext)
		out = append(out, string(raw))
	}
	return out
}

func TestASealedPollKeepsOnlyItsModesAndClosingInClear(t *testing.T) {
	h := newSealed(t)
	closes := h.Now.Add(time.Hour)
	m := h.poll(chat.NewSealedPoll{ClosesAt: &closes})
	want := chat.SealedPoll{MessageID: m.ID, Votes: chat.VotesChangeable, Ballot: chat.BallotOpen, ClosesAt: &closes}
	if m.SealedPoll == nil || m.SealedPoll.SealedPoll != want || !m.SealedPoll.CanVote || m.Interaction != nil || m.Markdown != "" {
		t.Errorf("posted %+v %+v, want the modes, closesAt and no form", m.SealedPoll, m.Interaction)
	}
	read, err := h.Service.Message(h.bob, m.ID)
	if err != nil || read.SealedPoll == nil || read.SealedPoll.SealedPoll != want || !read.SealedPoll.CanVote {
		t.Errorf("read %+v, %v", read.SealedPoll, err)
	}
}

func TestASealedPollIsHeldToItsRules(t *testing.T) {
	h := newSealed(t)
	past := h.Now.Add(-time.Minute)
	for name, p := range map[string]chat.NewSealedPoll{
		"closing past": {ClosesAt: &past},
		"other votes":  {Votes: "often"},
		"other ballot": {Ballot: "secret"},
	} {
		_, err := h.post(h.ada, p)
		if !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("%s: %v, want 422", name, err)
		}
	}
	_, err := h.post(h.ada, chat.NewSealedPoll{Ballot: chat.BallotAnonymous})
	if !errors.Is(err, polls.ErrAnonymousSealed) || !errors.Is(err, chat.ErrInvalidInput) || !strings.Contains(err.Error(), "outside review") {
		t.Errorf("anonymous: %v, want the problem that says it waits for a review", err)
	}
	plain := h.Channel(h.ada, "plans", chat.KindPublic)
	_, err = h.Messages.Post(h.ada, plain.ID, chat.NewMessage{Markdown: "Lunch?", SealedPoll: &chat.NewSealedPoll{}})
	if !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("without ciphertext: %v, want 422", err)
	}
}

func TestTheServerTakesOneBallotPerMember(t *testing.T) {
	h := newSealed(t)
	m := h.poll(chat.NewSealedPoll{Votes: chat.VotesFinal})
	h.Store.Events()
	voted, err := h.cast(h.bob, m, "bob: 1", false)
	if err != nil || voted.SealedPoll.Voters != 1 || !voted.SealedPoll.Voted || voted.SealedPoll.CanVote || voted.SealedPoll.CanChange {
		t.Fatalf("the first ballot: %+v, %v", voted.SealedPoll, err)
	}
	events := h.Store.Events()
	if len(events) != 1 || events[0].Type != chat.InteractionAnswered || events[0].UserID != h.bobID || events[0].MessageID != m.ID {
		t.Errorf("events %+v, want interaction.answered naming the voter", events)
	}
	if _, err := h.cast(h.bob, m, "bob: 2", false); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("a second ballot: %v, want 409", err)
	}
	if got := h.ballots(m); !slices.Equal(got, []string{"bob: 1"}) {
		t.Errorf("ballots %v, want bob's first", got)
	}
	answered := 0
	for _, e := range h.Audit.Entries() {
		if e.Action == audit.InteractionAnswered && e.Actor == h.bobID && e.Target == "messages/"+m.ID.String() {
			answered++
		}
	}
	if answered != 1 {
		t.Errorf("audited %d ballots, want 1", answered)
	}
}

func TestABallotIsReplacedOnlyWhereVotesAreChangeable(t *testing.T) {
	h := newSealed(t)
	changeable := h.poll(chat.NewSealedPoll{})
	if _, err := h.cast(h.bob, changeable, "bob: 1", false); err != nil {
		t.Fatal(err)
	}
	again, err := h.cast(h.bob, changeable, "bob: 2", true)
	if err != nil || again.SealedPoll.Voters != 1 || !again.SealedPoll.CanChange {
		t.Fatalf("replaced: %+v, %v", again.SealedPoll, err)
	}
	if got := h.ballots(changeable); !slices.Equal(got, []string{"bob: 2"}) {
		t.Errorf("ballots %v, want the replacing one only", got)
	}
	final := h.poll(chat.NewSealedPoll{Votes: chat.VotesFinal})
	if _, err := h.cast(h.bob, final, "bob: 1", false); err != nil {
		t.Fatal(err)
	}
	if _, err := h.cast(h.bob, final, "bob: 2", true); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("replace on a final poll: %v, want 409", err)
	}
	if got := h.ballots(final); !slices.Equal(got, []string{"bob: 1"}) {
		t.Errorf("final ballots %v, want the first", got)
	}
}

func TestASealedPollTakesNoBallotOnceClosed(t *testing.T) {
	h := newSealed(t)
	closes := h.Now.Add(time.Hour)
	timed := h.poll(chat.NewSealedPoll{ClosesAt: &closes})
	if _, err := h.cast(h.bob, timed, "bob: 1", false); err != nil {
		t.Fatal(err)
	}
	h.Now = closes
	if _, err := h.cast(h.cyd, timed, "cyd: 1", false); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("a first ballot at closesAt: %v, want 409", err)
	}
	if _, err := h.cast(h.bob, timed, "bob: 2", true); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("a replacing ballot at closesAt: %v, want 409", err)
	}
	read, err := h.Service.Message(h.cyd, timed.ID)
	if err != nil || read.SealedPoll.CanVote {
		t.Errorf("past its time: %+v, %v, want no vote offered", read.SealedPoll, err)
	}

	open := h.poll(chat.NewSealedPoll{})
	if _, err := h.polls.CloseSealed(h.bob, open.ID); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("closed by a member who neither sent nor owns: %v, want 403", err)
	}
	h.Store.Events()
	closed, err := h.polls.CloseSealed(h.ada, open.ID)
	if err != nil || closed.SealedPoll.ClosedAt == nil || closed.SealedPoll.CanVote {
		t.Fatalf("closed: %+v, %v", closed.SealedPoll, err)
	}
	if ev := h.Store.Events(); len(ev) != 1 || ev[0].Type != chat.PollClosed {
		t.Errorf("events %+v, want poll.closed", ev)
	}
	if _, err := h.polls.CloseSealed(h.ada, open.ID); err != nil || len(h.Store.Events()) != 0 {
		t.Errorf("closed again: %v, want nothing new", err)
	}
	if _, err := h.cast(h.bob, open, "bob: 1", false); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("a ballot after closing: %v, want 409", err)
	}
}

func TestOnlyMembersWhoArePeopleCastBallots(t *testing.T) {
	h := newSealed(t)
	m := h.poll(chat.NewSealedPoll{})
	outsider, _ := h.Member()
	if _, err := h.cast(outsider, m, "outsider", false); !chat.Unreadable(err) {
		t.Errorf("a non-member: %v, want refused", err)
	}
	tool, toolID := h.Member()
	if _, err := h.Channels.AddMember(h.ada, h.channel, toolID); err != nil {
		t.Fatal(err)
	}
	// The directory knows it as no person from here on (a service
	// account, an assistant).
	delete(h.Accounts, toolID)
	if _, err := h.cast(tool, m, "tool", false); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("an account that is no person: %v, want 403", err)
	}
	if got := h.ballots(m); len(got) != 0 {
		t.Errorf("ballots %v, want none", got)
	}
}

func TestABallotIsBoundedAndOfTheCurrentEpoch(t *testing.T) {
	h := newSealed(t)
	m := h.poll(chat.NewSealedPoll{})
	cast := func(ciphertext string, at int64) error {
		_, err := h.polls.CastSealedBallot(h.bob, m.ID, chat.SealedVoting{Ciphertext: ciphertext, Epoch: at})
		return err
	}
	tooLong := strings.Repeat("A", chat.MaxBallotCiphertext+4)
	for name, ciphertext := range map[string]string{"empty": "", "too long": tooLong, "no base64": "not*base64"} {
		if err := cast(ciphertext, current); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("%s: %v, want 422", name, err)
		}
	}
	if err := cast(sealed("bob"), current-1); !errors.Is(err, chat.ErrStaleEpoch) {
		t.Errorf("an old epoch: %v, want 409 stale epoch", err)
	}
	if err := cast(strings.Repeat("A", chat.MaxBallotCiphertext), current); err != nil {
		t.Errorf("at the bound: %v", err)
	}
}

// heldBallots are the poll's ballots in the hold's export.
func (h *sealedHarness) heldBallots(hold chat.Hold, m chat.MessageView) []chat.SealedBallot {
	h.T.Helper()
	for hm, err := range records.New(h.Service, h.Store).HeldMessages(h.T.Context(), hold, h.channel, uuid.UUID{}) {
		if err != nil {
			h.T.Fatal(err)
		}
		if hm.ID == m.ID {
			return hm.Ballots
		}
	}
	h.T.Fatal("the hold has no poll")
	return nil
}

func TestAHoldKeepsEveryReplacedBallotWithItsTime(t *testing.T) {
	h := newSealed(t)
	hold := chat.Hold{ID: uuid.NewV7(), Channels: []uuid.UUID{h.channel}}
	h.Holds.Now = chat.Held{hold}
	m := h.poll(chat.NewSealedPoll{})
	first := h.Now
	if _, err := h.cast(h.bob, m, "bob: 1", false); err != nil {
		t.Fatal(err)
	}
	h.Now = h.Now.Add(time.Minute)
	second := h.Now
	if _, err := h.cast(h.bob, m, "bob: 2", true); err != nil {
		t.Fatal(err)
	}
	if got := h.ballots(m); !slices.Equal(got, []string{"bob: 2"}) {
		t.Errorf("the chat lists %v, want only the current ballot", got)
	}
	type ballot struct {
		ciphertext     string
		cast, replaced time.Time
	}
	var got []ballot
	for _, b := range h.heldBallots(hold, m) {
		got = append(got, ballot{b.Ciphertext, b.CastAt, b.ReplacedAt})
	}
	want := []ballot{{sealed("bob: 1"), first, second}, {sealed("bob: 2"), second, time.Time{}}}
	if !slices.Equal(got, want) {
		t.Errorf("the hold has %+v, want %+v", got, want)
	}
}

func TestWithoutAHoldAReplacedBallotIsGone(t *testing.T) {
	h := newSealed(t)
	m := h.poll(chat.NewSealedPoll{})
	if _, err := h.cast(h.bob, m, "bob: 1", false); err != nil {
		t.Fatal(err)
	}
	if _, err := h.cast(h.bob, m, "bob: 2", true); err != nil {
		t.Fatal(err)
	}
	hold := chat.Hold{ID: uuid.NewV7(), Channels: []uuid.UUID{h.channel}}
	h.Holds.Now = chat.Held{hold}
	if got := h.heldBallots(hold, m); len(got) != 1 || got[0].Ciphertext != sealed("bob: 2") {
		t.Errorf("the hold has %+v, want the current ballot only", got)
	}
}

func TestADeletedSealedPollTakesItsBallotsButWhereHeld(t *testing.T) {
	h := newSealed(t)
	gone := h.poll(chat.NewSealedPoll{})
	if _, err := h.cast(h.bob, gone, "bob: 1", false); err != nil {
		t.Fatal(err)
	}
	if err := h.Messages.Delete(h.ada, gone.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.polls.SealedBallots(h.cyd, gone.ID, uuid.UUID{}, 50); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("ballots of a deleted poll: %v, want 404", err)
	}
	if d, err := records.New(h.Service, h.Store).PersonalDataOf(t.Context(), h.bobID); err != nil || len(d.Ballots) != 0 {
		t.Errorf("bob's export after the deletion: %+v, %v", d.Ballots, err)
	}

	hold := chat.Hold{ID: uuid.NewV7(), Channels: []uuid.UUID{h.channel}}
	h.Holds.Now = chat.Held{hold}
	kept := h.poll(chat.NewSealedPoll{})
	if _, err := h.cast(h.bob, kept, "bob: 1", false); err != nil {
		t.Fatal(err)
	}
	if err := h.Messages.Delete(h.ada, kept.ID); err != nil {
		t.Fatal(err)
	}
	if got := h.heldBallots(hold, kept); len(got) != 1 || !got[0].Kept || got[0].UserID != h.bobID {
		t.Errorf("the hold has %+v, want bob's ballot kept", got)
	}
}

func TestAPersonsExportAndErasureTakeTheirBallots(t *testing.T) {
	h := newSealed(t)
	m := h.poll(chat.NewSealedPoll{})
	if _, err := h.cast(h.bob, m, "bob: 1", false); err != nil {
		t.Fatal(err)
	}
	rec := records.New(h.Service, h.Store)
	d, err := rec.PersonalDataOf(t.Context(), h.bobID)
	if err != nil || len(d.Ballots) != 1 || d.Ballots[0].ChannelID != h.channel || d.Ballots[0].Ciphertext != sealed("bob: 1") {
		t.Fatalf("bob's export %+v, %v, want the ballot as sealed", d.Ballots, err)
	}
	if err := rec.EraseMember(t.Context(), h.bobID, []uuid.UUID{h.adaID}); err != nil {
		t.Fatal(err)
	}
	if got := h.ballots(m); len(got) != 0 {
		t.Errorf("ballots after bob's erasure %v, want none", got)
	}
}

func TestABallotOfSomeoneRemovedMeanwhileIsRefused(t *testing.T) {
	h := newSealed(t)
	m := h.poll(chat.NewSealedPoll{})
	h.RemoveOnWrite(h.channel, h.bobID)
	if _, err := h.cast(h.bob, m, "bob: 1", false); !chat.Unreadable(err) {
		t.Errorf("a ballot of bob, removed after its checks: %v, want refused", err)
	}
	h.Store.OnLock(nil)
	if got := h.ballots(m); len(got) != 0 {
		t.Errorf("ballots %v, want none", got)
	}
}

func TestABallotOnAPollDeletedMeanwhileIsRefused(t *testing.T) {
	h := newSealed(t)
	// A hold keeps the deleted poll's row, so only the message says it is gone.
	h.Holds.Now = chat.Held{{ID: uuid.NewV7(), Channels: []uuid.UUID{h.channel}}}
	m := h.poll(chat.NewSealedPoll{})
	h.Store.OnLock(func(tx chat.Store, _ uuid.UUID) {
		if err := tx.MarkDeleted(t.Context(), m.ID, h.Now); err != nil {
			t.Error(err)
		}
	})
	if _, err := h.cast(h.bob, m, "bob: 1", false); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("a ballot on a poll deleted after its checks: %v, want 404", err)
	}
	h.Store.OnLock(nil)
	if n, err := h.Store.BallotCounts(t.Context(), []uuid.UUID{m.ID}, h.bobID); err != nil || n[m.ID].Voters != 0 {
		t.Errorf("counts %+v, %v, want no ballot", n, err)
	}
}

func TestClosingASealedPollAgainIsNotAudited(t *testing.T) {
	h := newSealed(t)
	m := h.poll(chat.NewSealedPoll{})
	for range 2 {
		if _, err := h.polls.CloseSealed(h.ada, m.ID); err != nil {
			t.Fatal(err)
		}
	}
	closings := 0
	for _, e := range h.Audit.Entries() {
		if e.Action == audit.InteractionUpdated && e.Target == "messages/"+m.ID.String() {
			closings++
		}
	}
	if closings != 1 {
		t.Errorf("audited %d closings, want the one that closed it", closings)
	}
}
