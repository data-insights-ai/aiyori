// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package polls_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
	"github.com/data-insights-ai/aiyori/internal/chat/polls/blind/blindtest"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// seats are the devices in the channel's group: one per member, whose id
// is the member's.
type seats map[uuid.UUID]ed25519.PrivateKey

func (s seats) SeatKey(_ context.Context, _, userID, deviceID uuid.UUID) ([]byte, error) {
	key, ok := s[deviceID]
	if !ok || userID != deviceID {
		return nil, chat.ErrNotFound
	}
	return key.Public().(ed25519.PublicKey), nil
}

// blindHarness is a sealedHarness with a device per member and an
// anonymous poll of ada's, open an hour.
type blindHarness struct {
	*sealedHarness
	seats  seats
	public []byte
	poll   chat.MessageView
}

func newBlind(t *testing.T, votes chat.PollVotes) *blindHarness {
	h := &blindHarness{sealedHarness: newSealed(t), seats: seats{}}
	h.Service.SetSeatKeys(h.seats)
	for _, ctx := range []context.Context{h.ada, h.bob, h.cyd} {
		_, key, _ := ed25519.GenerateKey(rand.Reader)
		h.seats[idOf(t, ctx)] = key
	}
	h.poll, h.public = h.anonymous(votes)
	return h
}

func idOf(t *testing.T, ctx context.Context) uuid.UUID {
	t.Helper()
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return p.UserID
}

// anonymous posts an anonymous poll of ada's with a new key.
func (h *blindHarness) anonymous(votes chat.PollVotes) (chat.MessageView, []byte) {
	h.T.Helper()
	k, err := h.polls.BallotKey(h.ada)
	if err != nil || k.Private != nil {
		h.T.Fatalf("key %+v, %v, want one without its private half", k, err)
	}
	closes := h.Now.Add(time.Hour)
	return h.sealedHarness.poll(chat.NewSealedPoll{Ballot: chat.BallotAnonymous, Votes: votes, ClosesAt: &closes, KeyID: k.ID, Digest: blindtest.Digest}), k.Public
}

// take asks for v's token as ctx.
func (h *blindHarness) take(ctx context.Context, v *blindtest.Voter) ([]byte, error) {
	id := idOf(h.T, ctx)
	return h.polls.IssueToken(ctx, v.Poll, polls.TokenRequest{
		DeviceID: id, Epoch: current, Digest: v.Digest, Blinded: v.Blinded, Signature: v.Request(h.seats[id], 0, current),
	})
}

// voter is ctx's vote on m with its token.
func (h *blindHarness) voter(ctx context.Context, m chat.MessageView, public []byte) *blindtest.Voter {
	h.T.Helper()
	v := blindtest.NewVoter(h.T, public, h.channel, m.ID)
	signed, err := h.take(ctx, v)
	if err != nil {
		h.T.Fatalf("take a token: %v", err)
	}
	v.Finish(signed)
	return v
}

// close moves the clock to the poll's end and runs the round.
func (h *blindHarness) close() {
	h.T.Helper()
	h.Now = h.Now.Add(time.Hour)
	n, err := h.polls.Round(h.T.Context())
	if err != nil || n == 0 {
		h.T.Fatalf("round: %d, %v", n, err)
	}
}

func TestAnAnonymousSealedPollNeedsItsOwnKeyAndAnEnd(t *testing.T) {
	h := newBlind(t, chat.VotesFinal)
	k, err := h.polls.BallotKey(h.ada)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.polls.Round(t.Context()); err != nil {
		t.Fatal(err)
	}
	again, err := h.polls.BallotKey(h.ada)
	if err != nil || again.ID != k.ID {
		t.Errorf("the unused key again: %v, %v, want %v", again.ID, err, k.ID)
	}
	at := func(d time.Duration) *time.Time { return new(h.Now.Add(d)) }
	for name, p := range map[string]chat.NewSealedPoll{
		"no key":       {Digest: blindtest.Digest, ClosesAt: at(time.Hour)},
		"no digest":    {KeyID: k.ID, ClosesAt: at(time.Hour)},
		"short digest": {KeyID: k.ID, Digest: blindtest.Digest[1:], ClosesAt: at(time.Hour)},
		"no end":       {KeyID: k.ID, Digest: blindtest.Digest},
		"ends at once": {KeyID: k.ID, Digest: blindtest.Digest, ClosesAt: at(time.Minute)},
		"ends never":   {KeyID: k.ID, Digest: blindtest.Digest, ClosesAt: at(polls.MaxAnonymousOpen + time.Hour)},
	} {
		p.Ballot = chat.BallotAnonymous
		if _, err := h.post(h.ada, p); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("%s: %v, want 422", name, err)
		}
	}
	if _, err := h.post(h.ada, chat.NewSealedPoll{KeyID: k.ID}); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("a key on an open poll: %v, want 422", err)
	}
	if _, err := h.post(h.ada, chat.NewSealedPoll{Digest: blindtest.Digest}); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("a digest on an open poll: %v, want 422", err)
	}
	// 422, not 409: a device takes that for a stale epoch and tries again.
	p := chat.NewSealedPoll{Ballot: chat.BallotAnonymous, KeyID: k.ID, Digest: blindtest.Digest, ClosesAt: at(time.Hour)}
	if _, err := h.post(h.bob, p); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("another's key: %v, want 422", err)
	}
	if _, err := h.post(h.ada, p); err != nil {
		t.Fatal(err)
	}
	if _, err := h.post(h.ada, p); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("a used key: %v, want 422", err)
	}
	_, err = h.Messages.EditSealed(h.ada, h.poll.ID, &chat.Sealed{Ciphertext: sealed("other options"), Epoch: current})
	if !errors.Is(err, chat.ErrAnonymousPollKept) {
		t.Errorf("an edit of the poll: %v, want 409", err)
	}
}

func TestAMemberGetsOneToken(t *testing.T) {
	h := newBlind(t, chat.VotesFinal)
	v := blindtest.NewVoter(t, h.public, h.channel, h.poll.ID)
	first, err := h.take(h.bob, v)
	if err != nil {
		t.Fatal(err)
	}
	again, err := h.take(h.bob, v)
	if err != nil || !bytes.Equal(first, again) {
		t.Errorf("the lost answer again: %v, want the same signature", err)
	}
	if _, err := h.take(h.bob, blindtest.NewVoter(t, h.public, h.channel, h.poll.ID)); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("a second token: %v, want 409", err)
	}
	seen, err := h.Service.Message(h.bob, h.poll.ID)
	if err != nil || !seen.SealedPoll.Voted || seen.SealedPoll.CanVote || seen.SealedPoll.Voters != 0 {
		t.Errorf("bob sees %+v, %v, want voted and no count while open", seen.SealedPoll, err)
	}
}

func TestATokenNeedsAMembersDeviceInTheGroupsEpoch(t *testing.T) {
	h := newBlind(t, chat.VotesFinal)
	stranger, strangerID := h.Member()
	_, h.seats[strangerID], _ = ed25519.GenerateKey(rand.Reader)
	v := blindtest.NewVoter(t, h.public, h.channel, h.poll.ID)
	if _, err := h.take(stranger, v); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("no member: %v, want 404", err)
	}
	good := polls.TokenRequest{DeviceID: h.bobID, Epoch: current, Digest: v.Digest, Blinded: v.Blinded, Signature: v.Request(h.seats[h.bobID], 0, current)}
	for name, c := range map[string]struct {
		change func(*polls.TokenRequest)
		want   error
	}{
		"another's device":           {func(r *polls.TokenRequest) { r.DeviceID = h.adaID }, chat.ErrInvalidInput},
		"another's signature":        {func(r *polls.TokenRequest) { r.Signature = v.Request(h.seats[h.adaID], 0, current) }, chat.ErrInvalidInput},
		"another digest than signed": {func(r *polls.TokenRequest) { r.Digest = make([]byte, 32) }, chat.ErrInvalidInput},
		"a stale epoch": {func(r *polls.TokenRequest) {
			r.Epoch, r.Signature = current-1, v.Request(h.seats[h.bobID], 0, current-1)
		}, chat.ErrStaleEpoch},
		"another generation": {func(r *polls.TokenRequest) {
			r.Generation, r.Signature = 1, v.Request(h.seats[h.bobID], 1, current)
		}, chat.ErrStaleEpoch},
	} {
		r := good
		c.change(&r)
		if _, err := h.polls.IssueToken(h.bob, h.poll.ID, r); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

// A member who signs that they were shown another poll would make every
// device distrust the result: the server takes no such request.
func TestATokenIsForThePollAsItsAuthorPostedIt(t *testing.T) {
	h := newBlind(t, chat.VotesFinal)
	v := blindtest.NewVoter(t, h.public, h.channel, h.poll.ID)
	v.Digest = make([]byte, 32)
	if _, err := h.take(h.bob, v); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("another poll's digest: %v, want 422", err)
	}
	v.Digest = blindtest.Digest
	if _, err := h.take(h.bob, v); err != nil {
		t.Errorf("the poll's own after: %v", err)
	}
}

// ballotStore counts the transactions of a ballot.
type ballotStore struct {
	*chattest.Store
	begun int
}

func (s *ballotStore) InTx(ctx context.Context, fn func(context.Context, chat.Store) error) error {
	s.begun++
	return s.Store.InTx(ctx, fn)
}

// Anyone may send ballots: one without a token of the poll opens no
// transaction, so it locks nothing that voters or the closing wait for.
func TestABallotIsCheckedBeforeItLocksThePoll(t *testing.T) {
	h := newBlind(t, chat.VotesFinal)
	b := h.voter(h.bob, h.poll, h.public).Ballot(1)
	store := &ballotStore{Store: h.Store}
	service := polls.New(chat.NewService(store, h.Accounts, membackend.New(), chat.WithClock(func() time.Time { return h.Now })), store)
	bad := b
	bad.Token = make([]byte, len(b.Token))
	if err := service.CastAnonymousBallot(t.Context(), bad); !errors.Is(err, chat.ErrInvalidInput) || store.begun != 0 {
		t.Errorf("without a token: %v after %d transactions, want 422 and none", err, store.begun)
	}
	if err := service.CastAnonymousBallot(t.Context(), b); err != nil || store.begun != 1 {
		t.Errorf("with one: %v, %d transactions, want one", err, store.begun)
	}
}

// The attacks on the ballot box: a token used twice, by another, on
// another poll, and a ballot changed on its way.
func TestABallotCountsOnlyWithItsOwnToken(t *testing.T) {
	h := newBlind(t, chat.VotesFinal)
	v := h.voter(h.bob, h.poll, h.public)
	b := v.Ballot(1)
	for name, change := range map[string]func(*chat.AnonymousBallot){
		"changed ciphertext": func(b *chat.AnonymousBallot) { b.Ciphertext = make([]byte, len(b.Ciphertext)) },
		"another length": func(b *chat.AnonymousBallot) {
			short := *b
			short.Ciphertext = b.Ciphertext[:200]
			*b = v.Signed(short)
		},
		"no poll":       func(b *chat.AnonymousBallot) { b.MessageID = uuid.NewV7() },
		"made-up token": func(b *chat.AnonymousBallot) { b.Token = make([]byte, len(b.Token)) },
	} {
		bad := b
		change(&bad)
		if err := h.polls.CastAnonymousBallot(t.Context(), bad); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("%s: %v, want 422", name, err)
		}
	}
	thief := blindtest.NewVoter(t, h.public, h.channel, h.poll.ID)
	thief.Finish(must(h.take(h.cyd, thief))(t))
	stolen := thief.Ballot(1)
	stolen.Token, stolen.Randomizer = b.Token, b.Randomizer
	if err := h.polls.CastAnonymousBallot(t.Context(), thief.Signed(stolen)); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("another's token under one's own key: %v, want 422", err)
	}
	other, _ := h.anonymous(chat.VotesFinal)
	moved := b
	moved.MessageID = other.ID
	if err := h.polls.CastAnonymousBallot(t.Context(), v.Signed(moved)); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("the token on another poll: %v, want 422", err)
	}
	for range 2 { // the answer was lost: the same ballot again changes nothing
		if err := h.polls.CastAnonymousBallot(t.Context(), b); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.polls.CastAnonymousBallot(t.Context(), v.Ballot(2)); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("the token a second time on a final poll: %v, want 409", err)
	}
	if _, err := h.cast(h.bob, h.poll, "open", false); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("an open ballot that names its voter: %v, want 409", err)
	}
}

func TestAChangeableBallotIsReplacedByALaterOneOnly(t *testing.T) {
	h := newBlind(t, chat.VotesChangeable)
	v := h.voter(h.bob, h.poll, h.public)
	early, late := v.Ballot(1), v.Ballot(2)
	if err := h.polls.CastAnonymousBallot(t.Context(), late); err != nil {
		t.Fatal(err)
	}
	if err := h.polls.CastAnonymousBallot(t.Context(), early); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("an earlier ballot after the later: %v, want 409", err)
	}
	last := v.Ballot(3)
	if err := h.polls.CastAnonymousBallot(t.Context(), last); err != nil {
		t.Fatal(err)
	}
	h.votes(h.ada, h.cyd)
	h.close()
	page, err := h.polls.AnonymousBallots(h.cyd, h.poll.ID, nil, 10)
	revisions := make([]int, len(page.Items))
	for i, b := range page.Items {
		revisions[i] = int(b.Revision)
	}
	slices.Sort(revisions)
	if err != nil || !slices.Equal(revisions, []int{1, 1, 3}) {
		t.Errorf("revisions %v, %v, want of bob the last alone", revisions, err)
	}
}

// Of fewer than three ballots each voter would know the others': the
// server lists none, says that there are too few and keeps none.
func TestTooFewAnonymousBallotsAreNotListedNorKept(t *testing.T) {
	h := newBlind(t, chat.VotesFinal)
	h.votes(h.ada, h.bob)
	h.close()
	page, err := h.polls.AnonymousBallots(h.ada, h.poll.ID, nil, 1)
	if err != nil || !page.TooFew || len(page.Items) != 0 || page.Next != nil {
		t.Errorf("%+v, %v, want too few and no ballot", page, err)
	}
	kept, err := h.Store.AnonymousBallotsAfter(t.Context(), h.poll.ID, nil, 10)
	if err != nil || len(kept) != 0 {
		t.Errorf("kept %d, %v, want none", len(kept), err)
	}
	seen, err := h.Service.Message(h.cyd, h.poll.ID)
	if err != nil || seen.SealedPoll.Voters != 0 {
		t.Errorf("%d voters, %v, want none told", seen.SealedPoll.Voters, err)
	}
}

// A page smaller than the minimum is a page, not too few.
func TestAnonymousBallotsPage(t *testing.T) {
	h := newBlind(t, chat.VotesFinal)
	h.votes(h.ada, h.bob, h.cyd)
	h.close()
	first, err := h.polls.AnonymousBallots(h.ada, h.poll.ID, nil, 2)
	if err != nil || first.TooFew || len(first.Items) != 2 || first.Next == nil {
		t.Fatalf("first page %+v, %v", first, err)
	}
	rest, err := h.polls.AnonymousBallots(h.ada, h.poll.ID, first.Next, 2)
	if err != nil || rest.TooFew || len(rest.Items) != 1 || rest.Next != nil {
		t.Errorf("last page %+v, %v", rest, err)
	}
}

// What the server keeps and says while the poll is open and after it
// closed never joins a voter to a ballot: no event, audit entry or list
// before, and after it lists sorted by their own keys, without a time.
func TestNothingTellsWhoseBallotItIs(t *testing.T) {
	h := newBlind(t, chat.VotesFinal)
	h.Store.Events()
	audited := len(h.Audit.Entries())
	var want []uuid.UUID
	for _, ctx := range []context.Context{h.cyd, h.ada, h.bob} {
		v := h.voter(ctx, h.poll, h.public)
		want = append(want, idOf(t, ctx))
		if err := h.polls.CastAnonymousBallot(t.Context(), v.Ballot(1)); err != nil {
			t.Fatal(err)
		}
	}
	if events, entries := h.Store.Events(), h.Audit.Entries()[audited:]; len(events) != 0 || len(entries) != 0 {
		t.Errorf("while open: events %+v, audited %+v, want neither", events, entries)
	}
	if _, _, err := h.polls.BallotTokens(h.ada, h.poll.ID, uuid.UUID{}, 10); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("tokens while open: %v, want 409", err)
	}
	if _, err := h.polls.AnonymousBallots(h.ada, h.poll.ID, nil, 10); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("ballots while open: %v, want 409", err)
	}
	if _, err := h.polls.CloseSealed(h.ada, h.poll.ID); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("closing early: %v, want 409", err)
	}
	h.close()
	slices.SortFunc(want, uuid.UUID.Compare)
	tokens, erased, err := h.polls.BallotTokens(h.ada, h.poll.ID, uuid.UUID{}, 10)
	if err != nil || erased != 0 || !slices.Equal(want, usersOf(tokens.Items)) {
		t.Errorf("tokens of %v, %v, want %v", usersOf(tokens.Items), err, want)
	}
	page, err := h.polls.AnonymousBallots(h.ada, h.poll.ID, nil, 10)
	if err != nil || len(page.Items) != 3 || !slices.IsSortedFunc(page.Items, func(a, b chat.AnonymousBallot) int { return bytes.Compare(a.Key, b.Key) }) {
		t.Errorf("ballots %d, %v, want three by key", len(page.Items), err)
	}
	var voters []uuid.UUID
	for _, e := range h.Audit.Entries()[audited:] {
		if e.Action != audit.PollVoted {
			t.Errorf("audited %v, want only that they voted", e.Action)
		}
		voters = append(voters, e.Actor)
	}
	if !slices.Equal(voters, want) {
		t.Errorf("audited %v at closing, want %v by account", voters, want)
	}
}

// Neither what is kept of a token nor a ballot has a field for a time, and
// a ballot none for an account.
func TestTokensAndBallotsHaveNoTime(t *testing.T) {
	t.Parallel()
	for _, kind := range []reflect.Type{reflect.TypeFor[chat.BallotToken](), reflect.TypeFor[chat.AnonymousBallot]()} {
		for f := range kind.Fields() {
			if f.Type == reflect.TypeFor[time.Time]() || f.Type == reflect.TypeFor[*time.Time]() {
				t.Errorf("%s.%s keeps a time", kind, f.Name)
			}
		}
	}
	if _, ok := reflect.TypeFor[chat.AnonymousBallot]().FieldByName("UserID"); ok {
		t.Error("a ballot names an account")
	}
}

// votes casts a ballot of each.
func (h *blindHarness) votes(people ...context.Context) {
	h.T.Helper()
	for _, ctx := range people {
		if err := h.polls.CastAnonymousBallot(h.T.Context(), h.voter(ctx, h.poll, h.public).Ballot(1)); err != nil {
			h.T.Fatal(err)
		}
	}
}

func usersOf(tokens []chat.BallotToken) []uuid.UUID {
	out := make([]uuid.UUID, len(tokens))
	for i, t := range tokens {
		out[i] = t.UserID
	}
	return out
}

func TestAClosedAnonymousPollTakesAndSignsNothing(t *testing.T) {
	h := newBlind(t, chat.VotesChangeable)
	v := h.voter(h.bob, h.poll, h.public)
	h.Now = h.Now.Add(time.Hour) // its time came; the round has not run yet
	if err := h.polls.CastAnonymousBallot(t.Context(), v.Ballot(1)); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("a late ballot: %v, want 409", err)
	}
	if _, err := h.take(h.cyd, blindtest.NewVoter(t, h.public, h.channel, h.poll.ID)); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("a late token: %v, want 409", err)
	}
	if n, err := h.polls.Round(t.Context()); err != nil || n != 1 {
		t.Fatalf("round: %d, %v", n, err)
	}
	if p, err := h.Store.AnonymousPollForUpdate(t.Context(), h.poll.ID); err != nil || p.Private != nil {
		t.Errorf("the closed poll keeps its private key (%v)", err)
	}
	seen, err := h.Service.Message(h.cyd, h.poll.ID)
	if err != nil || seen.SealedPoll.ClosedAt == nil || seen.SealedPoll.CanVote || seen.SealedPoll.Voters != 0 {
		t.Errorf("closed: %+v, %v, want no ballot counted", seen.SealedPoll, err)
	}
}

func TestErasureTakesWhoVotedAndLeavesTheBallot(t *testing.T) {
	h := newBlind(t, chat.VotesFinal)
	v := h.voter(h.bob, h.poll, h.public)
	if err := h.polls.CastAnonymousBallot(t.Context(), v.Ballot(1)); err != nil {
		t.Fatal(err)
	}
	data, err := h.Store.PersonalData(t.Context(), h.bobID)
	if err != nil || len(data.Voted) != 1 || data.Voted[0].MessageID != h.poll.ID || len(data.Ballots) != 0 {
		t.Errorf("bob's export %+v, %v, want that he voted and no ballot", data.Voted, err)
	}
	h.votes(h.ada, h.cyd)
	if err := h.Store.ErasePersonal(t.Context(), h.bobID, nil); err != nil {
		t.Fatal(err)
	}
	h.close()
	tokens, erased, err := h.polls.BallotTokens(h.ada, h.poll.ID, uuid.UUID{}, 10)
	if err != nil || len(tokens.Items) != 2 || erased != 1 {
		t.Errorf("tokens %+v, erased %d, %v, want two and one erased", tokens.Items, erased, err)
	}
	page, err := h.polls.AnonymousBallots(h.ada, h.poll.ID, nil, 10)
	if err != nil || len(page.Items) != 3 {
		t.Errorf("ballots %d, %v, want the one nobody can name among them", len(page.Items), err)
	}
}

// must fails the test on err and returns v.
func must[T any](v T, err error) func(testing.TB) T {
	return func(t testing.TB) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}
