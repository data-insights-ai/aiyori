// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scheduledmessages_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages/scheduledmessagestest"
)

var toolScopes = []string{identity.ScopeChatRead, identity.ScopeChatWrite, identity.ScopeScheduleRead, identity.ScopeScheduleWrite}

// proposing is Ada, her service account (an AI tool) calling with its
// key, and a channel both are members of.
type proposing struct {
	*scheduledmessagestest.Harness
	ada       context.Context
	adaID     uuid.UUID
	tool      context.Context
	toolID    uuid.UUID
	channelID uuid.UUID
}

func newProposing(t *testing.T) proposing {
	h := scheduledmessagestest.NewHarness(t)
	ada, adaID := h.Person()
	tool, toolID := h.ServiceAccount(adaID, toolScopes...)
	c := h.Channel(ada, "plans")
	h.Join(ada, c.ID, toolID)
	return proposing{Harness: h, ada: ada, adaID: adaID, tool: tool, toolID: toolID, channelID: c.ID}
}

func (p proposing) propose(text string) scheduledmessages.Proposal {
	p.T.Helper()
	m, err := p.Service.Propose(p.tool, scheduledmessages.NewProposal{ChannelID: p.channelID, Markdown: text})
	if err != nil {
		p.T.Fatalf("propose: %v", err)
	}
	return m
}

// A tool's proposal posts nothing; its owner sees it, edits it and sends
// it, and it is posted as the tool.
func TestTheOwnerSendsAProposalAsTheirTool(t *testing.T) {
	p := newProposing(t)
	m := p.propose("Draft: we ship Friday")
	if m.UserID != p.toolID || m.OwnerID != p.adaID {
		t.Fatalf("proposal: %+v", m)
	}
	if got := p.Messages(p.ada, p.channelID); slices.Contains(got, "Draft: we ship Friday") {
		t.Fatalf("posted before the owner sent it: %v", got)
	}
	waiting, err := p.Service.Waiting(p.ada, uuid.UUID{}, nil, 10)
	if err != nil || len(waiting) != 1 || waiting[0].ID != m.ID {
		t.Fatalf("the owner's list: %+v, %v", waiting, err)
	}
	if other, err := p.Service.Waiting(p.ada, uuid.NewV7(), nil, 10); err != nil || len(other) != 0 {
		t.Errorf("another channel's list: %+v, %v", other, err)
	}
	if events := p.EventsOf(scheduledmessages.ProposalChanged); len(events) != 1 || events[0].UserID != p.adaID || events[0].MessageProposalID != m.ID {
		t.Errorf("events: %+v", events)
	}

	sent, err := p.Service.SendProposal(p.ada, m.ID, new("We ship Friday."))
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if sent.AuthorID != p.toolID || sent.Markdown != "We ship Friday." {
		t.Errorf("sent: by %v %q", sent.AuthorID, sent.Markdown)
	}
	if got := p.Messages(p.ada, p.channelID); !slices.Contains(got, "We ship Friday.") {
		t.Errorf("channel: %v", got)
	}
	if _, err := p.Service.MessageProposal(p.ada, m.ID); !errors.Is(err, scheduledmessages.ErrNotFound) {
		t.Errorf("a sent proposal stays: %v", err)
	}
	if _, err := p.Service.SendProposal(p.ada, m.ID, nil); !errors.Is(err, scheduledmessages.ErrNotFound) {
		t.Errorf("sent twice: %v", err)
	}
	if n := len(p.EventsOf(scheduledmessages.ProposalChanged)); n != 2 {
		t.Errorf("events after the send: %d", n)
	}
}

// Only the tool's owner decides: anyone else finds nothing, and the tool
// itself may read and take back its proposal but not send it.
func TestOnlyTheOwnerDecidesOnAProposal(t *testing.T) {
	p := newProposing(t)
	m := p.propose("hello")
	bob, _ := p.Person()
	for name, err := range map[string]error{
		"get":     errOf(p.Service.MessageProposal(bob, m.ID)),
		"send":    errOf(p.Service.SendProposal(bob, m.ID, nil)),
		"discard": p.Service.DiscardProposal(bob, m.ID),
	} {
		if !errors.Is(err, scheduledmessages.ErrNotFound) {
			t.Errorf("another person's %s: %v", name, err)
		}
	}
	if list, _ := p.Service.Waiting(bob, uuid.UUID{}, nil, 10); len(list) != 0 {
		t.Errorf("another person's list: %+v", list)
	}
	if _, err := p.Service.Decides(p.tool, m.ID); !errors.Is(err, scheduledmessages.ErrNotFound) {
		t.Errorf("the tool decides its own: %v", err)
	}
	if _, err := p.Service.MessageProposal(p.tool, m.ID); err != nil {
		t.Errorf("the tool reads its own: %v", err)
	}
	if _, err := p.Service.SendProposal(p.tool, m.ID, nil); !errors.Is(err, scheduledmessages.ErrForbidden) {
		t.Errorf("the tool sends its own: %v", err)
	}
	if err := p.Service.DiscardProposal(p.tool, m.ID); err != nil {
		t.Errorf("the tool takes it back: %v", err)
	}
	other := p.propose("again")
	if err := p.Service.DiscardProposal(p.ada, other.ID); err != nil {
		t.Errorf("the owner discards: %v", err)
	}
	if got := p.Messages(p.ada, p.channelID); slices.Contains(got, "hello") || slices.Contains(got, "again") {
		t.Errorf("a discarded proposal was posted: %v", got)
	}
}

// Only a person's own service account proposes, and only where it may
// post; a tool that proposes in a loop stops at MaxProposals.
func TestWhoProposesWhere(t *testing.T) {
	p := newProposing(t)
	in := scheduledmessages.NewProposal{ChannelID: p.channelID, Markdown: "x"}
	if _, err := p.Service.Propose(p.ada, in); !errors.Is(err, scheduledmessages.ErrForbidden) {
		t.Errorf("a person proposes: %v", err)
	}
	readOnly := p.Key(p.toolID, identity.ScopeChatRead, identity.ScopeScheduleWrite)
	if _, err := p.Service.Propose(readOnly, in); !errors.Is(err, scheduledmessages.ErrForbidden) {
		t.Errorf("a key without chat:write: %v", err)
	}
	elsewhere := p.Channel(p.ada, "elsewhere")
	if _, err := p.Service.Propose(p.tool, scheduledmessages.NewProposal{ChannelID: elsewhere.ID, Markdown: "x"}); err == nil {
		t.Error("proposed in a channel the tool is not a member of")
	}
	for range scheduledmessages.MaxProposals {
		p.propose("x")
	}
	if _, err := p.Service.Propose(p.tool, in); !errors.Is(err, scheduledmessages.ErrConflict) {
		t.Errorf("one past the limit: %v", err)
	}
}

// A proposal is sent with what the tool's key may do now: once the key is
// revoked or the tool left the channel, sending is a conflict and the
// proposal stays for its owner to discard.
func TestAProposalTheToolCanNoLongerPostStays(t *testing.T) {
	p := newProposing(t)
	m := p.propose("hello")
	tool, _ := identity.PrincipalFrom(p.tool)
	scopes := p.Accounts.Keys[tool.KeyID]
	delete(p.Accounts.Keys, tool.KeyID)
	if _, err := p.Service.SendProposal(p.ada, m.ID, nil); !errors.Is(err, scheduledmessages.ErrConflict) {
		t.Errorf("revoked key: %v", err)
	}
	p.Accounts.Keys[tool.KeyID] = scopes
	if err := p.Parts.RemoveMember(p.ada, p.channelID, p.toolID); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Service.SendProposal(p.ada, m.ID, nil); !errors.Is(err, scheduledmessages.ErrConflict) {
		t.Errorf("the tool left: %v", err)
	}
	if _, err := p.Service.MessageProposal(p.ada, m.ID); err != nil {
		t.Errorf("the proposal is gone: %v", err)
	}
}

// The owner's export holds the proposals waiting for them; erasing the
// owner or the tool deletes them.
func TestProposalsArePersonalData(t *testing.T) {
	p := newProposing(t)
	p.propose("one")
	if all, err := p.Service.ProposalsFor(t.Context(), p.adaID); err != nil || len(all) != 1 || all[0].Markdown != "one" {
		t.Fatalf("export: %+v, %v", all, err)
	}
	if err := p.Service.DeleteAllOf(t.Context(), p.toolID); err != nil {
		t.Fatal(err)
	}
	if all, _ := p.Service.ProposalsFor(t.Context(), p.adaID); len(all) != 0 {
		t.Errorf("after the tool's erasure: %+v", all)
	}
	p.propose("two")
	if err := p.Service.DeleteAllOf(t.Context(), p.adaID); err != nil {
		t.Fatal(err)
	}
	if all, _ := p.Service.ProposalsFor(t.Context(), p.adaID); len(all) != 0 {
		t.Errorf("after the owner's erasure: %+v", all)
	}
}

// postFails is chat whose post is refused (err), or goes through and then
// answers err, as a timeout after the commit would.
type postFails struct {
	scheduledmessages.Chat
	err    error
	posted bool
}

func (f postFails) Post(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) (chat.MessageView, error) {
	if f.posted {
		if _, err := f.Chat.Post(ctx, channelID, in); err != nil {
			return chat.MessageView{}, err
		}
	}
	return chat.MessageView{}, f.err
}

// A post chat refuses keeps the proposal as the tool wrote it, not with
// the owner's edit. One whose answer is lost after chat took it (a
// timeout) stays claimed: a send after the lease, or the round, finds the
// message posted under the claimed id, and it is posted once.
func TestAFailedSendPostsOnce(t *testing.T) {
	p := newProposing(t)
	m := p.propose("the tool's text")
	refusing := scheduledmessages.NewService(p.Store, postFails{Chat: p.Parts, err: chat.ErrArchived}, p.Parts, p.Accounts,
		scheduledmessages.WithClock(p.Clock))
	if _, err := refusing.SendProposal(p.ada, m.ID, new("the owner's edit")); !errors.Is(err, scheduledmessages.ErrConflict) {
		t.Fatalf("refused send: %v", err)
	}
	kept, err := p.Service.MessageProposal(p.ada, m.ID)
	if err != nil || kept.Markdown != m.Markdown || !kept.ClaimedUntil.IsZero() {
		t.Errorf("kept: %+v, %v", kept, err)
	}

	late := scheduledmessages.NewService(p.Store, postFails{Chat: p.Parts, err: errors.New("timeout"), posted: true}, p.Parts, p.Accounts,
		scheduledmessages.WithClock(p.Clock))
	if _, err := late.SendProposal(p.ada, m.ID, nil); err == nil {
		t.Fatal("the late answer's error was lost")
	}
	if _, err := p.Service.SendProposal(p.ada, m.ID, nil); !errors.Is(err, scheduledmessages.ErrConflict) {
		t.Errorf("sent again while the first send holds it: %v", err)
	}
	p.Now = p.Now.Add(scheduledmessages.DefaultLease + time.Second)
	sent, err := p.Service.SendProposal(p.ada, m.ID, new("another edit"))
	if err != nil || sent.AuthorID != p.toolID {
		t.Errorf("a send after the lease: %+v, %v; want the message posted first", sent, err)
	}
	if _, err := p.Service.MessageProposal(p.ada, m.ID); !errors.Is(err, scheduledmessages.ErrNotFound) {
		t.Errorf("a proposal that was posted stays: %v", err)
	}
	posted := 0
	for _, text := range p.Messages(p.ada, p.channelID) {
		if text == "the tool's text" || text == "another edit" {
			posted++
		}
	}
	if posted != 1 {
		t.Errorf("posted %d times: %v", posted, p.Messages(p.ada, p.channelID))
	}
}

// The round settles a send that ended midway: a proposal whose message
// chat has goes, one chat does not have waits again for its owner.
func TestTheRoundSettlesALapsedSend(t *testing.T) {
	p := newProposing(t)
	posted, unposted := p.propose("posted"), p.propose("not posted")
	late := scheduledmessages.NewService(p.Store, postFails{Chat: p.Parts, err: errors.New("timeout"), posted: true}, p.Parts, p.Accounts,
		scheduledmessages.WithClock(p.Clock))
	lost := scheduledmessages.NewService(p.Store, postFails{Chat: p.Parts, err: errors.New("timeout")}, p.Parts, p.Accounts,
		scheduledmessages.WithClock(p.Clock))
	if _, err := late.SendProposal(p.ada, posted.ID, nil); err == nil {
		t.Fatal("no error")
	}
	if _, err := lost.SendProposal(p.ada, unposted.ID, nil); err == nil {
		t.Fatal("no error")
	}
	if n, err := p.Service.SettleProposals(t.Context()); err != nil || n != 0 {
		t.Errorf("settled %d within the lease: %v", n, err)
	}
	p.Now = p.Now.Add(scheduledmessages.DefaultLease + time.Second)
	if n, err := p.Service.SettleProposals(t.Context()); err != nil || n != 2 {
		t.Errorf("settled %d: %v", n, err)
	}
	if _, err := p.Service.MessageProposal(p.ada, posted.ID); !errors.Is(err, scheduledmessages.ErrNotFound) {
		t.Errorf("the posted one stays: %v", err)
	}
	waiting, err := p.Service.MessageProposal(p.ada, unposted.ID)
	if err != nil || !waiting.ClaimedUntil.IsZero() {
		t.Errorf("the unposted one: %+v, %v", waiting, err)
	}
	if _, err := p.Service.SendProposal(p.ada, unposted.ID, nil); err != nil {
		t.Errorf("sending it again: %v", err)
	}
}

// The owner sends what their tool proposed only while they could still
// have it propose: not into a conversation they do not read (someone's
// direct conversation with the tool), and not once the workspace lets
// only admins create service accounts. The proposal stays.
func TestTheOwnerSendsOnlyWhileTheyStillMayUseTheTool(t *testing.T) {
	p := newProposing(t)
	bob, _ := p.Person()
	direct, err := p.Parts.OpenDirect(bob, []uuid.UUID{p.toolID})
	if err != nil {
		t.Fatal(err)
	}
	m, err := p.Service.Propose(p.tool, scheduledmessages.NewProposal{ChannelID: direct.ID, Markdown: "to bob"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Service.SendProposal(p.ada, m.ID, new("the owner's words to bob")); !errors.Is(err, scheduledmessages.ErrForbidden) {
		t.Errorf("sent into a conversation the owner does not read: %v", err)
	}

	here := p.propose("hello")
	limited := p.Accounts
	limited.AdminsCreate = true
	service := scheduledmessages.NewService(p.Store, p.Parts, p.Parts, limited, scheduledmessages.WithClock(p.Clock))
	if _, err := service.SendProposal(p.ada, here.ID, nil); !errors.Is(err, scheduledmessages.ErrForbidden) {
		t.Errorf("sent while only admins create service accounts: %v", err)
	}
	for _, id := range []uuid.UUID{m.ID, here.ID} {
		if _, err := p.Service.MessageProposal(p.ada, id); err != nil {
			t.Errorf("a refused proposal is gone: %v", err)
		}
	}
}

// A proposal waits at most ProposalMaxAge, and none of a disabled account
// waits at all: the round drops them and tells the owner.
func TestTheRoundDropsOldProposalsAndThoseOfDisabledAccounts(t *testing.T) {
	p := newProposing(t)
	old := p.propose("old")
	p.Now = p.Now.Add(scheduledmessages.ProposalMaxAge)
	fresh := p.propose("fresh")
	p.Now = p.Now.Add(time.Second)
	before := len(p.EventsOf(scheduledmessages.ProposalChanged))
	if n, err := p.Service.DropStaleProposals(t.Context()); err != nil || n != 1 {
		t.Errorf("dropped %d: %v", n, err)
	}
	if _, err := p.Service.MessageProposal(p.ada, old.ID); !errors.Is(err, scheduledmessages.ErrNotFound) {
		t.Errorf("an old proposal stays: %v", err)
	}
	if _, err := p.Service.MessageProposal(p.ada, fresh.ID); err != nil {
		t.Errorf("a fresh one went: %v", err)
	}
	if n := len(p.EventsOf(scheduledmessages.ProposalChanged)) - before; n != 1 {
		t.Errorf("events: %d", n)
	}
	p.Accounts.Enabled[p.toolID] = false
	if n, err := p.Service.DropStaleProposals(t.Context()); err != nil || n != 1 {
		t.Errorf("dropped %d of a disabled account: %v", n, err)
	}
	if _, err := p.Service.MessageProposal(p.ada, fresh.ID); !errors.Is(err, scheduledmessages.ErrNotFound) {
		t.Errorf("a disabled account's proposal stays: %v", err)
	}
}

// A sent proposal is in the audit log by its owner, with whether they
// edited it and never its text.
func TestASentProposalIsAudited(t *testing.T) {
	p := newProposing(t)
	log := &audittest.Recorder{}
	service := scheduledmessages.NewService(p.Store, p.Parts, p.Parts, p.Accounts, scheduledmessages.WithClock(p.Clock), scheduledmessages.WithAudit(log))
	for _, edit := range []*string{nil, new("edited")} {
		m := p.propose("as proposed")
		sent, err := service.SendProposal(p.ada, m.ID, edit)
		if err != nil {
			t.Fatal(err)
		}
		e := log.Last(t)
		want := map[string]string{"account": p.toolID.String(), "proposal": m.ID.String(), "edited": strconv.FormatBool(edit != nil)}
		if e.Action != audit.MessageProposalSent || e.Actor != p.adaID || e.Target != "messages/"+sent.ID.String() || !maps.Equal(e.Details, want) {
			t.Errorf("entry %+v", e)
		}
	}
}

// A send after one that posted nothing takes a new id, so the message
// sorts, and counts as unread, by when it was posted: after a refused
// post at once, after a lost one once the round settled it.
func TestASendAfterAFailedOnePostsWithAFreshID(t *testing.T) {
	p := newProposing(t)
	refused, lost := p.propose("refused first"), p.propose("lost first")
	refusing := scheduledmessages.NewService(p.Store, postFails{Chat: p.Parts, err: chat.ErrArchived}, p.Parts, p.Accounts,
		scheduledmessages.WithClock(p.Clock))
	if _, err := refusing.SendProposal(p.ada, refused.ID, nil); !errors.Is(err, scheduledmessages.ErrConflict) {
		t.Fatalf("refused send: %v", err)
	}
	losing := scheduledmessages.NewService(p.Store, postFails{Chat: p.Parts, err: errors.New("timeout")}, p.Parts, p.Accounts,
		scheduledmessages.WithClock(p.Clock))
	if _, err := losing.SendProposal(p.ada, lost.ID, nil); err == nil {
		t.Fatal("the lost answer's error was lost")
	}
	p.Now = p.Now.Add(scheduledmessages.DefaultLease + time.Second)
	if _, err := p.Service.SettleProposals(t.Context()); err != nil {
		t.Fatal(err)
	}
	if waiting, err := p.Service.MessageProposal(p.ada, lost.ID); err != nil || waiting.MessageID != (uuid.UUID{}) {
		t.Errorf("the settled one keeps an id: %+v, %v", waiting, err)
	}
	latest := p.Post(p.ada, p.channelID, "meanwhile")
	for _, m := range []scheduledmessages.Proposal{refused, lost} {
		sent, err := p.Service.SendProposal(p.ada, m.ID, nil)
		if err != nil || sent.ID.Compare(latest.ID) <= 0 {
			t.Errorf("%q sent as %v, %v; want an id after %v", m.Markdown, sent.ID, err, latest.ID)
		}
	}
}

// A send the round settles as posted is audited as the owner's, and so
// is one a later send finds posted; either says whether the text posted
// was the owner's edit, as the first send posted it.
func TestASettledSendIsAuditedWithTheFirstSendsEdit(t *testing.T) {
	p := newProposing(t)
	log := &audittest.Recorder{}
	audited := scheduledmessages.NewService(p.Store, p.Parts, p.Parts, p.Accounts, scheduledmessages.WithClock(p.Clock), scheduledmessages.WithAudit(log))
	late := scheduledmessages.NewService(p.Store, postFails{Chat: p.Parts, err: errors.New("timeout"), posted: true}, p.Parts, p.Accounts,
		scheduledmessages.WithClock(p.Clock))
	byRound, bySend := p.propose("by the round"), p.propose("by a send")
	for _, m := range []scheduledmessages.Proposal{byRound, bySend} {
		if _, err := late.SendProposal(p.ada, m.ID, new("the owner's words")); err == nil {
			t.Fatal("the late answer's error was lost")
		}
	}
	p.Now = p.Now.Add(scheduledmessages.DefaultLease + time.Second)
	if _, err := audited.SendProposal(p.ada, bySend.ID, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := audited.SettleProposals(t.Context()); err != nil {
		t.Fatal(err)
	}
	entries := log.Entries()
	if len(entries) != 2 {
		t.Fatalf("entries %+v", entries)
	}
	for _, e := range entries {
		if e.Action != audit.MessageProposalSent || e.Actor != p.adaID || e.Details["edited"] != "true" {
			t.Errorf("entry %+v", e)
		}
	}
}

// stallingChat is chat whose PostedBy runs then (a stall, or another
// send meanwhile) before it answers, and which counts the posts.
type stallingChat struct {
	scheduledmessages.Chat
	then  func()
	posts *int
}

func (c stallingChat) PostedBy(ctx context.Context, userID, channelID, id uuid.UUID) (bool, error) {
	if c.then != nil {
		c.then()
	}
	return c.Chat.PostedBy(ctx, userID, channelID, id)
}

func (c stallingChat) Post(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) (chat.MessageView, error) {
	*c.posts++
	return c.Chat.Post(ctx, channelID, in)
}

// A send whose questions to chat ran past half the lease from before its
// claim posts nothing: its claim may lapse before the post commits, and
// the round would then decide on its id while it posts.
func TestASendThatStalledPastItsDeadlinePostsNothing(t *testing.T) {
	p := newProposing(t)
	m := p.propose("hello")
	losing := scheduledmessages.NewService(p.Store, postFails{Chat: p.Parts, err: errors.New("timeout")}, p.Parts, p.Accounts,
		scheduledmessages.WithClock(p.Clock))
	if _, err := losing.SendProposal(p.ada, m.ID, nil); err == nil {
		t.Fatal("the lost answer's error was lost")
	}
	p.Now = p.Now.Add(scheduledmessages.DefaultLease + time.Second)
	posts := 0
	stalling := stallingChat{Chat: p.Parts, posts: &posts, then: func() { p.Now = p.Now.Add(scheduledmessages.DefaultLease / 2) }}
	service := scheduledmessages.NewService(p.Store, stalling, p.Parts, p.Accounts, scheduledmessages.WithClock(p.Clock))
	if _, err := service.SendProposal(p.ada, m.ID, nil); err == nil {
		t.Error("a stalled send succeeded")
	}
	if posts != 0 {
		t.Errorf("posted %d times after the deadline", posts)
	}
}

// A send the round and the owner settle at the same time is audited once.
func TestASendSettledTwiceIsAuditedOnce(t *testing.T) {
	p := newProposing(t)
	m := p.propose("hello")
	late := scheduledmessages.NewService(p.Store, postFails{Chat: p.Parts, err: errors.New("timeout"), posted: true}, p.Parts, p.Accounts,
		scheduledmessages.WithClock(p.Clock))
	if _, err := late.SendProposal(p.ada, m.ID, nil); err == nil {
		t.Fatal("the late answer's error was lost")
	}
	p.Now = p.Now.Add(scheduledmessages.DefaultLease + time.Second)
	log := &audittest.Recorder{}
	owner := scheduledmessages.NewService(p.Store, p.Parts, p.Parts, p.Accounts, scheduledmessages.WithClock(p.Clock), scheduledmessages.WithAudit(log))
	posts := 0
	var once func()
	// The owner sends again while the round asks chat about the lapsed
	// claim: both find the message posted.
	once = func() {
		once = func() {}
		if _, err := owner.SendProposal(p.ada, m.ID, nil); err != nil {
			t.Errorf("the owner's send: %v", err)
		}
	}
	round := scheduledmessages.NewService(p.Store, stallingChat{Chat: p.Parts, posts: &posts, then: func() { once() }}, p.Parts, p.Accounts,
		scheduledmessages.WithClock(p.Clock), scheduledmessages.WithAudit(log))
	if _, err := round.SettleProposals(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := len(log.Entries()); n != 1 {
		t.Errorf("audited %d times: %+v", n, log.Entries())
	}
}
