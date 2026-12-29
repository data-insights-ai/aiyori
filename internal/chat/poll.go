// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// A poll (docs/explanation/documents-and-polls.md) is a message with a form: its question is the
// message's text, its form a ChoicePicker of the options that the polls
// part derives from it, so its votes are the form's answers and are
// kept, exported, erased and held as those are. The poll adds its modes,
// its times and whether its closing was told (internal/chat/polls).

// PollVotes says whether a voter may replace their vote.
type PollVotes string

// The vote modes: replaceable until the poll closes, or the first vote
// stays.
const (
	VotesChangeable PollVotes = "changeable"
	VotesFinal      PollVotes = "final"
)

// PollBallot says who sees who chose what.
type PollBallot string

// BallotOpen: every reader of the conversation sees who chose what.
// BallotAnonymous: nobody sees who chose what; the poll keeps that a
// person voted and the choice apart from it (internal/chat/polls).
const (
	BallotOpen      PollBallot = "open"
	BallotAnonymous PollBallot = "anonymous"
)

// CountsFrom is how many must have voted on an anonymous poll for its
// counts to show at closing; before closing none show (docs/explanation/documents-and-polls.md).
const CountsFrom = 3

// Anonymous reports whether nobody may see who chose what.
func (p Poll) Anonymous() bool { return p.Ballot == BallotAnonymous }

// Tally is what readers see of an anonymous poll: nothing while it is
// open; at closing how many voted and, where CountsFrom did, the counts;
// and whether the caller voted.
type Tally struct {
	Voters      int
	Counts      map[string]int
	CountsShown bool
	Voted       bool
}

// Poll is what a poll adds to its message's interaction.
type Poll struct {
	MessageID       uuid.UUID
	Multiple        bool
	Votes           PollVotes
	Ballot          PollBallot
	ClosesAt        *time.Time
	RemindAt        *time.Time
	RecordsDecision bool
	// RemindedAt is when the reminder went, ClosedAt when poll.closed was
	// written: each happens once.
	RemindedAt *time.Time
	ClosedAt   *time.Time
}

// Due reports whether the poll's closing time has come at now: it takes
// no vote from then, whether or not the poll round closed it yet.
func (p Poll) Due(now time.Time) bool { return p.ClosesAt != nil && !now.Before(*p.ClosesAt) }

// Changeable reports whether a vote may be replaced.
func (p Poll) Changeable() bool { return p.Votes == VotesChangeable }

// NewPoll is what a message is posted with to be a poll.
type NewPoll struct {
	Options  []string
	Multiple bool
	ClosesAt *time.Time
	RemindAt *time.Time
	// Votes and Ballot take their defaults (changeable, open) when empty,
	// RecordsDecision when nil (on).
	Votes           PollVotes
	Ballot          PollBallot
	RecordsDecision *bool
}

// PollOption is one option of a poll as readers see it.
type PollOption struct {
	Value string
	Label string
	Votes int
}

// PollView is a poll as the caller sees it: its options with their
// counts, how many voted and the caller's own choice.
type PollView struct {
	Poll
	Options []PollOption
	Voters  int
	// Mine is the caller's own choice on an open poll; an anonymous poll
	// shows nobody a choice, so nothing that reads as the caller (a key, a
	// tool reading as its owner, a kept answer) carries one.
	Mine []string
	// Voted: the caller voted.
	Voted bool
	// CanChange: the caller voted and may replace the vote now; a first
	// vote goes by the form's CanAnswer.
	CanChange bool
	// CountsShown is false on an anonymous poll while it is open (its
	// counts and voters read 0) and, closed, where fewer than CountsFrom
	// voted (its counts read 0).
	CountsShown bool
	// Linkable: an anonymous poll not closed yet, whose voters and choices
	// someone with the database and SECRETS_KEK could link until then.
	Linkable bool
}

// PollField and PollAction are the field and the button of a poll's
// derived form: a vote is the action PollAction with the chosen options'
// values selected in PollField.
const (
	PollField  = "choice"
	PollAction = "vote"
)

// PollViewOf is p as the caller sees it: the options of its form i with
// their counts, the voters and the caller's own vote.
func PollViewOf(p Poll, i Interaction, counts map[string]int, sum AnswerSummary) *PollView {
	v := &PollView{Poll: p, Voters: sum.Count, Options: optionsOf(i, counts), Voted: sum.Mine != nil, CountsShown: true}
	if sum.Mine != nil {
		v.Mine = sum.Mine.Values[PollField].Selected
	}
	return v
}

// AnonymousPollViewOf is the anonymous poll p as the caller sees it: the
// tally closing showed, whether they voted, never what.
func AnonymousPollViewOf(p Poll, i Interaction, t Tally) *PollView {
	return &PollView{
		Poll: p, Voters: t.Voters, Options: optionsOf(i, t.Counts), Voted: t.Voted,
		CountsShown: t.CountsShown, Linkable: p.ClosedAt == nil,
	}
}

// optionsOf are the options of the poll's form i with their counts.
func optionsOf(i Interaction, counts map[string]int) []PollOption {
	var out []PollOption
	for _, c := range i.UI.Components {
		if c.Name != PollField {
			continue
		}
		for _, o := range c.Options {
			out = append(out, PollOption{Value: o.Value, Label: o.Label, Votes: counts[o.Value]})
		}
	}
	return out
}

// PollStore keeps polls beside their interactions.
type PollStore interface {
	// InsertPoll stores p; an anonymous one with, when its votes are
	// changeable, a new secret its choices are filed under.
	InsertPoll(ctx context.Context, p Poll) error
	// PollsOf returns the polls of those of ids that are one.
	PollsOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Poll, error)
	// PollCounts counts the votes of each option value of the polls.
	PollCounts(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]map[string]int, error)
	// AnonymousTallies returns the tallies of the anonymous polls among
	// ids, with whether caller voted.
	AnonymousTallies(ctx context.Context, ids []uuid.UUID, caller uuid.UUID) (map[uuid.UUID]Tally, error)
	// AnonymousPollHasVotes reports whether someone voted on the
	// anonymous poll of messageID, not who.
	AnonymousPollHasVotes(ctx context.Context, messageID uuid.UUID) (bool, error)
}

// pollsForKey marks a context whose polls are posted for another person.
type pollsForKey struct{}

// PollsFor marks ctx so that the workspace's rule on who creates polls
// (PollCreation) is checked for owner, not for the caller: a workflow's
// account posts the polls of its owner, whose rights decide (docs/explanation/workflows.md,
// "Identity"). Only that rule moves to owner; posting in the place stays
// the caller's. Only code in the process sets it: no request carries it.
func PollsFor(ctx context.Context, owner identity.Principal) context.Context {
	return context.WithValue(ctx, pollsForKey{}, owner)
}

// MayCreatePolls is nil when rules let the poll creator of ctx (the owner
// PollsFor marked, else the caller) post polls, ErrForbidden otherwise.
func MayCreatePolls(ctx context.Context, rules identity.Workspace) error {
	creator, ok := ctx.Value(pollsForKey{}).(identity.Principal)
	if !ok {
		var err error
		if creator, err = identity.PrincipalFrom(ctx); err != nil {
			return err
		}
	}
	if rules.PollCreation != "" && !rules.PollCreation.Allows(creator) {
		return fmt.Errorf("%w: only admins create polls here", ErrForbidden)
	}
	return nil
}

// MayCreatePolls is MayCreatePolls by the workspace's rules.
func (s *Service) MayCreatePolls(ctx context.Context) error {
	rules, err := s.rules(ctx)
	if err != nil {
		return err
	}
	return MayCreatePolls(ctx, rules)
}

// A sealed poll (docs/explanation/documents-and-polls.md, "Polls, sealed") is a poll of an end-to-end
// encrypted channel: its question and options are sealed in its message's
// ciphertext, and each ballot is a ciphertext of the channel's group that
// names the poll inside. The server keeps in clear only what it bounds
// ballots by (the modes and closesAt) and who voted when; members' devices
// open the ballots and tally (internal/chat/polls).

// MaxBallotCiphertext bounds a ballot in base64 characters: an MLS
// PrivateMessage of a poll's id and at most identity.MaxPollOptions choices
// with the sender's signature fits in a few hundred bytes, so 3 KiB leaves
// room for padding while a member cannot park message-sized data in the
// ballot box.
const MaxBallotCiphertext = 4096

// SealedPoll is what the server keeps of a sealed poll.
type SealedPoll struct {
	MessageID uuid.UUID
	Votes     PollVotes
	Ballot    PollBallot
	ClosesAt  *time.Time
	// ClosedAt is when its sender or a channel owner closed it.
	ClosedAt *time.Time
}

// Closed reports whether the poll takes no ballot at now: closed by hand
// or past its closesAt.
func (p SealedPoll) Closed(now time.Time) bool {
	return p.ClosedAt != nil || p.ClosesAt != nil && !now.Before(*p.ClosesAt)
}

// NewSealedPoll is what a sealed message is posted with to be a poll.
// Votes and Ballot take their defaults (changeable, open) when empty.
type NewSealedPoll struct {
	Votes    PollVotes
	Ballot   PollBallot
	ClosesAt *time.Time
	// KeyID is the author's unused key (BallotKey) an anonymous one signs
	// its tokens with, and Digest its device's keyed digest of what the poll
	// seals, which every request for a token must name.
	KeyID  uuid.UUID
	Digest []byte
}

// SealedBallot is a voter's ballot on a sealed poll as their device
// sealed it.
type SealedBallot struct {
	MessageID  uuid.UUID
	UserID     uuid.UUID
	Ciphertext string
	CastAt     time.Time
	// ReplacedAt is when a later ballot replaced it, for one only a legal
	// hold keeps (docs/explanation/legal-holds.md); zero for any other.
	ReplacedAt time.Time
	// Kept marks a ballot that left the chat (replaced, with its poll or
	// its erased voter) and only a legal hold keeps.
	Kept bool
}

// SealedVoting is a ballot cast: its ciphertext, the epoch it was sealed
// in, and Replace to replace the caller's earlier one.
type SealedVoting struct {
	Ciphertext string
	Epoch      int64
	Replace    bool
}

// BallotCount is how many voted on a sealed poll and whether the caller did:
// on an anonymous one none until it closed, and whether they took a token.
type BallotCount struct {
	Voters int
	Voted  bool
}

// SealedPollView is a sealed poll as the caller sees it.
type SealedPollView struct {
	SealedPoll
	Voters int
	Voted  bool
	// CanVote: the caller may cast a first ballot now; CanChange: they
	// voted and may replace it now.
	CanVote, CanChange bool
}

// SealedPollStore keeps sealed polls beside their messages.
type SealedPollStore interface {
	AnonymousPollStore
	InsertSealedPoll(ctx context.Context, p SealedPoll) error
	// SealedPollsOf returns the sealed polls among ids.
	SealedPollsOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]SealedPoll, error)
	// BallotCounts counts the ballots of the polls among ids, with whether
	// caller cast one.
	BallotCounts(ctx context.Context, ids []uuid.UUID, caller uuid.UUID) (map[uuid.UUID]BallotCount, error)
	// DeleteSealedPoll deletes a deleted message's poll with its ballots.
	DeleteSealedPoll(ctx context.Context, messageID uuid.UUID) error
}

// withSealedPolls adds their sealed polls to listed messages of the
// encrypted channel c that are not deleted, as the caller sees them; a
// channel that is not encrypted has none.
func (s *Service) withSealedPolls(ctx context.Context, c Channel, views []MessageView) error {
	if !c.Encrypted {
		return nil
	}
	var caller uuid.UUID
	if p, err := identity.PrincipalFrom(ctx); err == nil {
		caller = p.UserID
	}
	var ids []uuid.UUID
	for _, v := range views {
		if !v.Deleted() {
			ids = append(ids, v.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	found, err := s.store.SealedPollsOf(ctx, ids)
	if err != nil || len(found) == 0 {
		return err
	}
	counts, err := s.store.BallotCounts(ctx, ids, caller)
	if err != nil {
		return err
	}
	// postsIn refuses every encrypted channel (Writable): a ballot is
	// ciphertext, which takes a member of a channel not archived.
	may := false
	if CiphertextWritable(c) == nil && caller != (uuid.UUID{}) {
		_, err := s.store.Member(ctx, c.ID, caller)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		may = err == nil
	}
	now := s.now()
	for n := range views {
		if p, ok := found[views[n].ID]; ok {
			views[n].SealedPoll = SealedPollViewOf(p, counts[p.MessageID], may, now)
		}
	}
	return nil
}

// SealedPollViewOf is p as a caller sees it who may vote while it is open
// (may), with its ballots counted.
func SealedPollViewOf(p SealedPoll, n BallotCount, may bool, now time.Time) *SealedPollView {
	open := may && !p.Closed(now)
	return &SealedPollView{
		SealedPoll: p, Voters: n.Voters, Voted: n.Voted,
		CanVote: open && !n.Voted, CanChange: open && n.Voted && p.Votes == VotesChangeable,
	}
}
