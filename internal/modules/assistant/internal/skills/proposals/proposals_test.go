// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package proposals_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills/proposals"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

const skillMD = "---\nname: summarize\ndescription: Summarize a thread in three points.\n---\nSummarize the thread in three points.\n"

const betterMD = "---\nname: summarize\ndescription: Summarize a thread in three points.\n---\nSummarize the thread in three points. Name who decided what.\n"

type admins []uuid.UUID

func (a admins) AdminIDs(context.Context) ([]uuid.UUID, error) { return a, nil }

// channel is a channel as the run reads it: its kind and owners.
type channel struct {
	kind      chat.Kind
	encrypted bool
	owners    []uuid.UUID
}

// channels are the channels by id; any other is not found.
type channels map[uuid.UUID]channel

func (c channels) Channel(_ context.Context, id uuid.UUID) (chat.ChannelView, error) {
	ch, ok := c[id]
	if !ok {
		return chat.ChannelView{}, chat.ErrNotFound
	}
	return chat.ChannelView{ID: id, Kind: ch.kind, Encrypted: ch.encrypted}, nil
}

func (c channels) Members(context.Context, uuid.UUID) ([]chat.Member, error) { return nil, nil }

func (c channels) OwnerIDs(_ context.Context, id uuid.UUID) ([]uuid.UUID, error) {
	return c[id].owners, nil
}

// managed lets nobody but admins manage an assistant's skills; owners
// names the assistants' owners.
type managed struct{ owners map[uuid.UUID]*uuid.UUID }

func (managed) Managed(ctx context.Context, id uuid.UUID) (assistant.Assistant, error) {
	if p, _ := identity.PrincipalFrom(ctx); p.ActsAsAdmin() {
		return assistant.Assistant{ID: id}, nil
	}
	return assistant.Assistant{}, assistant.ErrForbidden
}

func (m managed) OwnerOf(_ context.Context, id uuid.UUID) (*uuid.UUID, error) {
	return m.owners[id], nil
}

type recorder struct{ entries []audit.Entry }

func (r *recorder) Record(_ context.Context, e audit.Entry) { r.entries = append(r.entries, e) }

type fixture struct {
	skills        *assistanttest.Skills
	store         *assistanttest.SkillProposals
	writer        *skills.Service
	service       *proposals.Service
	audit         *recorder
	person, admin uuid.UUID
	other         uuid.UUID
	channel       uuid.UUID
	assistantID   uuid.UUID
	as            func(uuid.UUID) context.Context
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	f := fixture{
		skills: assistanttest.NewSkills(), store: assistanttest.NewSkillProposals(), audit: &recorder{},
		person: uuid.NewV7(), admin: uuid.NewV7(), other: uuid.NewV7(), channel: uuid.NewV7(), assistantID: uuid.NewV7(),
	}
	f.as = func(id uuid.UUID) context.Context {
		role := identity.RoleMember
		if id == f.admin {
			role = identity.RoleAdmin
		}
		return identity.WithPrincipal(context.Background(), identity.Principal{UserID: id, Role: role, SessionID: uuid.NewV7()})
	}
	f.writers(channels{}, managed{})
	return f
}

// writers serves the skills, and with them who writes a scope, on the
// channels and assistants given.
func (f *fixture) writers(c channels, m managed) {
	f.writer = skills.NewService(skills.Ports{Store: f.skills, Channels: c, Assistants: m, Admins: admins{f.admin}})
	f.service = proposals.NewService(proposals.Ports{Store: f.store, Skills: f.skills, Writer: f.writer, Audit: f.audit})
}

// ownSkill is the person's approved skill.
func (f fixture) ownSkill(t *testing.T) skills.View {
	t.Helper()
	ctx := f.as(f.person)
	v, err := f.writer.Create(ctx, skills.NewSkill{Scope: skills.ScopePerson, Files: []skills.File{{Path: "SKILL.md", Content: []byte(skillMD)}}})
	if err != nil {
		t.Fatal(err)
	}
	if v, err = f.writer.Approve(ctx, v.ID, v.Digest); err != nil {
		t.Fatal(err)
	}
	return v
}

func (f fixture) propose(id uuid.UUID, files ...runs.ProposedFile) (runs.ProposedSkill, error) {
	return f.service.ProposeSkill(context.Background(), runs.SkillProposal{
		SkillID: id, Files: files, Reason: "The person asked twice who decided.", AssistantID: f.assistantID, RequestedBy: f.person, RunID: uuid.NewV7(),
	})
}

// A run's change waits for the person whose skill it is: it names the
// skill's files with the proposed ones in place, and it tells them,
// once per proposal and person, from the assistant.
func TestAProposedChangeWaitsForTheSkillsPerson(t *testing.T) {
	f := newFixture(t)
	skill := f.ownSkill(t)
	stored, err := f.propose(skill.ID,
		runs.ProposedFile{Path: "SKILL.md", Content: betterMD}, runs.ProposedFile{Path: "references/example.md", Content: "Ann decided."})
	if err != nil {
		t.Fatal(err)
	}
	if stored.Name != "summarize" || stored.Told != 1 {
		t.Errorf("proposed %+v", stored)
	}
	p, err := f.store.Proposal(context.Background(), stored.ID)
	if err != nil || p.SkillID != skill.ID || p.BaseDigest != skill.Digest || !slices.Equal(p.Recipients, []uuid.UUID{f.person}) {
		t.Fatalf("stored %+v: %v", p, err)
	}
	told := f.store.Told()
	r, ok := told[0].(notify.Request)
	if len(told) != 1 || !ok || r.ID != proposals.RequestID(p.ID, f.person) || r.ActorID != f.assistantID ||
		r.Recipients[0] != (notify.Recipient{UserID: f.person, Source: proposals.SourceSkillProposal}) || r.ChannelID != uuid.Nil() {
		t.Errorf("told %+v", told)
	}
	if ev := f.store.Events(); len(ev) != 1 || ev[0].Type != assistant.SkillProposalUpdated || ev[0].ID != p.ID {
		t.Errorf("events %+v", ev)
	}
	// Nothing of it is used: the skill is as it was.
	got, err := f.writer.Skill(f.as(f.person), skill.ID)
	if err != nil || got.Digest != skill.Digest || !got.Approved() {
		t.Errorf("the skill changed before anyone accepted: %+v %v", got.Skill, err)
	}
}

// A proposal that breaks the format, changes nothing, is for an imported
// skill, names a skill that exists, or comes once too many waits, is
// refused in words the model reads.
func TestAProposalIsRefusedWithItsReason(t *testing.T) {
	f := newFixture(t)
	skill := f.ownSkill(t)
	if _, err := f.propose(skill.ID, runs.ProposedFile{Path: "SKILL.md", Content: skillMD}); !errors.Is(err, assistant.ErrInvalidInput) {
		t.Errorf("unchanged: %v", err)
	}
	var invalid *skills.Invalid
	if _, err := f.propose(skill.ID, runs.ProposedFile{Path: "SKILL.md", Content: "no frontmatter"}); !errors.As(err, &invalid) {
		t.Errorf("broken: %v", err)
	}
	_, err := f.service.ProposeSkill(context.Background(), runs.SkillProposal{
		Scope: "person", OwnerID: f.person, Files: []runs.ProposedFile{{Path: "SKILL.md", Content: betterMD}}, Reason: "Again.",
		AssistantID: f.assistantID, RunID: uuid.NewV7(),
	})
	if !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("a new skill of a name its scope has: %v", err)
	}
	if _, err := f.service.ProposeSkill(context.Background(), runs.SkillProposal{SkillID: skill.ID, Reason: " "}); !errors.Is(err, assistant.ErrInvalidInput) {
		t.Errorf("no reason: %v", err)
	}
	for i := range proposals.MaxPending {
		md := betterMD + string(rune('a'+i)) + "\n"
		if _, err := f.propose(skill.ID, runs.ProposedFile{Path: "SKILL.md", Content: md}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.propose(skill.ID, runs.ProposedFile{Path: "SKILL.md", Content: betterMD}); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("one too many: %v", err)
	}
}

// A new skill reaches who may add it (skills.Service.Writers): a
// channel's owners, an assistant's owner, else the admins; the
// organization's, the admins. A direct or encrypted conversation binds no
// skills, so none is proposed for one.
func TestANewSkillReachesWhoMayAddIt(t *testing.T) {
	f := newFixture(t)
	owner, assistantOwner, ownerless, orphan, direct, sealed := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	f.writers(channels{
		f.channel: {kind: chat.KindPublic, owners: []uuid.UUID{owner}}, orphan: {kind: chat.KindPrivate},
		direct: {kind: chat.KindDirect, owners: []uuid.UUID{owner}}, sealed: {kind: chat.KindPrivate, encrypted: true, owners: []uuid.UUID{owner}},
	}, managed{owners: map[uuid.UUID]*uuid.UUID{f.assistantID: &assistantOwner}})
	for _, id := range []uuid.UUID{direct, sealed} {
		_, err := f.service.ProposeSkill(context.Background(), runs.SkillProposal{
			Scope: "channel", OwnerID: id, Files: []runs.ProposedFile{{Path: "SKILL.md", Content: skillMD}}, Reason: "Comes again.",
			AssistantID: f.assistantID, RunID: uuid.NewV7(),
		})
		if !errors.Is(err, assistant.ErrInvalidInput) {
			t.Errorf("a direct or encrypted channel: %v", err)
		}
	}
	for _, c := range []struct {
		scope string
		owner uuid.UUID
		want  uuid.UUID
	}{
		{"channel", f.channel, owner}, {"channel", orphan, f.admin}, {"assistant", f.assistantID, assistantOwner},
		{"assistant", ownerless, f.admin}, {"organization", uuid.Nil(), f.admin}, {"person", f.person, f.person},
	} {
		stored, err := f.service.ProposeSkill(context.Background(), runs.SkillProposal{
			Scope: c.scope, OwnerID: c.owner, Files: []runs.ProposedFile{{Path: "SKILL.md", Content: skillMD}}, Reason: "Comes again.",
			AssistantID: f.assistantID, RunID: uuid.NewV7(),
		})
		if err != nil {
			t.Fatalf("%s: %v", c.scope, err)
		}
		p, _ := f.store.Proposal(context.Background(), stored.ID)
		if !slices.Equal(p.Recipients, []uuid.UUID{c.want}) {
			t.Errorf("%s %s: told %v, want %v", c.scope, c.owner, p.Recipients, c.want)
		}
	}
}

// The person whose skill it is lists and compares the proposal; nobody
// else sees it, an admin not even for a person's skill, which only its
// person writes.
func TestOnlyWhoMayWriteTheSkillSeesItsProposal(t *testing.T) {
	f := newFixture(t)
	skill := f.ownSkill(t)
	stored, err := f.propose(skill.ID, runs.ProposedFile{Path: "SKILL.md", Content: betterMD})
	if err != nil {
		t.Fatal(err)
	}
	for _, who := range []uuid.UUID{f.other, f.admin} {
		if list, err := f.service.List(f.as(who)); err != nil || len(list) != 0 {
			t.Errorf("listed for another: %+v %v", list, err)
		}
		if _, err := f.service.Get(f.as(who), stored.ID); !errors.Is(err, assistant.ErrNotFound) {
			t.Errorf("read by another: %v", err)
		}
		if err := f.service.Reject(f.as(who), stored.ID); !errors.Is(err, assistant.ErrNotFound) {
			t.Errorf("rejected by another: %v", err)
		}
	}
	list, err := f.service.List(f.as(f.person))
	if err != nil || len(list) != 1 {
		t.Fatalf("list %+v: %v", list, err)
	}
	d, err := f.service.Get(f.as(f.person), stored.ID)
	if err != nil || d.SkillDigest != skill.Digest || len(d.Files) != 1 ||
		string(d.Files[0].Current) != skillMD || string(d.Files[0].Proposed) != betterMD {
		t.Errorf("details %+v: %v", d, err)
	}
}

// Accepting writes the skill through the skills service and approves it,
// ends the proposal and settles its notification; a skill changed since
// the comparison is a conflict, and the proposal waits on.
func TestAcceptingWritesTheSkillAndEndsTheProposal(t *testing.T) {
	f := newFixture(t)
	skill := f.ownSkill(t)
	stored, err := f.propose(skill.ID, runs.ProposedFile{Path: "SKILL.md", Content: betterMD})
	if err != nil {
		t.Fatal(err)
	}
	ctx := f.as(f.person)
	if _, err := f.service.Accept(ctx, stored.ID, proposals.Acceptance{SkillDigest: "sha256:old"}); !errors.Is(err, assistant.ErrConflict) {
		t.Fatalf("a stale comparison: %v", err)
	}
	v, err := f.service.Accept(ctx, stored.ID, proposals.Acceptance{SkillDigest: skill.Digest})
	if err != nil {
		t.Fatal(err)
	}
	if v.Digest != stored.Digest || !v.Approved() || v.Body != "Summarize the thread in three points. Name who decided what.\n" {
		t.Errorf("written %+v", v)
	}
	if _, err := f.store.Proposal(context.Background(), stored.ID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("the proposal stays: %v", err)
	}
	told := f.store.Told()
	// Settled after it was told: the relay keeps the order of one key.
	r, _ := told[0].(notify.Request)
	g, ok := told[len(told)-1].(notify.Gone)
	if !ok || g != (notify.Gone{UserID: f.person, RequestID: proposals.RequestID(stored.ID, f.person)}) || g.Key() != r.Key() {
		t.Errorf("not settled: %+v", told)
	}
	e := f.audit.entries[len(f.audit.entries)-1]
	if e.Action != audit.SkillProposalAccepted || e.Actor != f.person || e.Details["edited"] != "false" || e.Details["skill"] != skill.ID.String() {
		t.Errorf("audit %+v", e)
	}
}

// The person edits before accepting: the edited files are written, and a
// new skill goes into its scope.
func TestAnEditedNewSkillIsWrittenAsEdited(t *testing.T) {
	f := newFixture(t)
	stored, err := f.service.ProposeSkill(context.Background(), runs.SkillProposal{
		Scope: "person", OwnerID: f.person, Files: []runs.ProposedFile{{Path: "SKILL.md", Content: skillMD}}, Reason: "Comes every week.",
		AssistantID: f.assistantID, RequestedBy: f.person, RunID: uuid.NewV7(),
	})
	if err != nil {
		t.Fatal(err)
	}
	v, err := f.service.Accept(f.as(f.person), stored.ID, proposals.Acceptance{Files: []skills.File{{Path: "SKILL.md", Content: []byte(betterMD)}}})
	if err != nil {
		t.Fatal(err)
	}
	if v.Scope != skills.ScopePerson || v.OwnerID != f.person || v.Body != "Summarize the thread in three points. Name who decided what.\n" || !v.Approved() {
		t.Errorf("written %+v", v)
	}
	if e := f.audit.entries[len(f.audit.entries)-1]; e.Details["edited"] != "true" {
		t.Errorf("audit %+v", e)
	}
}

// Rejecting deletes the proposal with its files and keeps the skill.
func TestRejectingKeepsNothing(t *testing.T) {
	f := newFixture(t)
	skill := f.ownSkill(t)
	stored, err := f.propose(skill.ID, runs.ProposedFile{Path: "SKILL.md", Content: betterMD})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.service.Reject(f.as(f.person), stored.ID); err != nil {
		t.Fatal(err)
	}
	if files, _ := f.store.Files(context.Background(), stored.ID); len(files) != 0 {
		t.Errorf("files kept: %v", files)
	}
	if got, _ := f.writer.Skill(f.as(f.person), skill.ID); got.Digest != skill.Digest {
		t.Error("the skill changed")
	}
	if e := f.audit.entries[len(f.audit.entries)-1]; e.Action != audit.SkillProposalRejected {
		t.Errorf("audit %+v", e)
	}
}

// The person's export holds the proposals of their runs; erasing them
// settles their notifications.
func TestAPersonsProposalsAreExportedAndErased(t *testing.T) {
	f := newFixture(t)
	skill := f.ownSkill(t)
	if _, err := f.propose(skill.ID, runs.ProposedFile{Path: "SKILL.md", Content: betterMD}); err != nil {
		t.Fatal(err)
	}
	mine, err := f.service.PersonalProposals(context.Background(), f.person)
	if err != nil || len(mine) != 1 || mine[0].Reason != "The person asked twice who decided." || len(mine[0].Files) != 1 {
		t.Fatalf("export %+v: %v", mine, err)
	}
	if err := f.service.EraseProposalsOf(context.Background(), f.person); err != nil {
		t.Fatal(err)
	}
	if left, _ := f.store.ProposalsOf(context.Background(), f.person); len(left) != 0 {
		t.Errorf("left %+v", left)
	}
}
