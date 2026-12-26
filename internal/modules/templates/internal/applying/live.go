// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying

// What each kind of part says now, and its owner's operation that writes
// it anew, as the caller. Writing and undoing name what they replace, by
// the owner's version or by the content itself (a channel's name and
// topic, a skill's digest), which the owner compares: a part somebody
// changed meanwhile is a conflict and keeps what they wrote.

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
)

// errGone is a part that is there no more, though the caller reads where
// it was.
var errGone = errors.New("templates/applying: the part is gone")

// live is a part as it is now.
type live struct {
	content Content
	// kept is a part that is not the template's to write.
	kept bool
	// since is a document's, whose own read says whether it is as written.
	since *documents.Since
	// wanted is what the part is to say of what the new version writes: a
	// data set gains columns and loses none.
	wanted func(next Content) Content
	// show puts what it will say into its preview, refuses says why the
	// caller may not write that, and write does.
	show    func(want Content)
	refuses func(want Content) error
	write   func(ctx context.Context, want Content) (rewritten, error)
}

// rewritten is what a part's rewriting did beside its content, and how to
// take it back, nil where it failed before it wrote anything.
type rewritten struct {
	back     func(context.Context) error
	approved bool
	written  *time.Time
}

// live reads part, which st is the new version of.
func (s *Service) live(ctx context.Context, u *updating, st *step, part AppliedPart) (live, error) {
	st.preview.ChannelID = part.ChannelID
	l := live{wanted: func(next Content) Content { return next }, show: func(Content) {}}
	var err error
	switch st.part.Kind {
	case definition.KindChannel:
		st.preview.ChannelID = uuid.UUID{}
		err = s.liveChannel(ctx, st, part, &l)
	case definition.KindAgent:
		err = s.liveAssistant(ctx, st, part, &l)
	case definition.KindMembership:
		err = s.liveMembership(ctx, u, st, part, &l)
	case definition.KindDataSet:
		err = s.liveDataSet(ctx, u, st, part, &l)
	case definition.KindWorkflow:
		err = s.liveWorkflow(ctx, st, part, &l)
	case definition.KindSkill:
		err = s.liveSkill(ctx, u, st, part, &l)
	case definition.KindDocument:
		err = s.liveDocument(ctx, u, st, part, &l)
	}
	return l, err
}

func (s *Service) liveChannel(ctx context.Context, st *step, part AppliedPart, l *live) error {
	cctx, err := as(ctx, identity.ScopeChatWrite)
	if err != nil {
		return err
	}
	c, err := s.p.Chat.Channel(cctx, part.ID)
	if err != nil {
		return err
	}
	if c.Archived() {
		return errGone
	}
	l.content = Content{Name: c.Name, Topic: c.Topic}
	l.show = func(want Content) {
		st.preview.Channel = &ChannelPreview{Name: want.Name, Kind: c.Kind, Topic: want.Topic, Labels: []string{}, Members: []uuid.UUID{}, Guests: []string{}}
	}
	l.refuses = func(want Content) error {
		if p, _ := identity.PrincipalFrom(cctx); c.Role != chat.RoleOwner && !p.ActsAsAdmin() {
			return chat.ErrForbidden
		}
		if want.Name == c.Name {
			return nil
		}
		_, err := s.p.NewChannels.CheckNewChannel(cctx, channels.NewChannel{Name: want.Name, Kind: c.Kind, Topic: want.Topic})
		return err
	}
	l.write = func(ctx context.Context, want Content) (rewritten, error) {
		wctx, err := as(ctx, identity.ScopeChatWrite)
		if err != nil {
			return rewritten{}, err
		}
		put := func(ctx context.Context, was channels.Named, to Content) (chat.ChannelView, error) {
			return s.p.NewChannels.UpdateChannel(ctx, c.ID, channels.ChannelChange{Name: &to.Name, Topic: &to.Topic, Was: &was})
		}
		next, err := put(wctx, channels.Named{Name: c.Name, Topic: c.Topic}, want)
		if err != nil {
			return rewritten{}, err
		}
		return rewritten{back: scoped(identity.ScopeChatWrite, func(ctx context.Context) error {
			_, err := put(ctx, channels.Named{Name: next.Name, Topic: next.Topic}, l.content)
			return err
		})}, nil
	}
	return nil
}

func (s *Service) liveAssistant(ctx context.Context, st *step, part AppliedPart, l *live) error {
	keyed, err := s.keyed(ctx)
	if err != nil {
		return err
	}
	actx, err := as(ctx, identity.ScopeAssistantRead)
	if err != nil {
		return err
	}
	a, err := s.p.Assistants.Assistant(actx, part.ID)
	if err != nil {
		return err
	}
	l.content, l.kept = Content{Name: a.DisplayName, Instructions: a.Instructions}, !part.Created
	l.show = func(want Content) {
		if l.kept {
			want = l.content
		}
		st.preview.Assistant = &AssistantPreview{
			ID: a.ID, DisplayName: want.Name, Instructions: want.Instructions, Keeps: l.kept, Provider: a.Provider, Model: a.Model, Keyed: keyed[a.Provider],
		}
	}
	l.refuses = func(want Content) error {
		wctx, err := as(ctx, identity.ScopeAssistantWrite)
		if err != nil {
			return err
		}
		if _, err := s.p.Assistants.Managed(wctx, a.ID); err != nil {
			return err
		}
		if _, err := identity.NormalizeName("displayName", want.Name); err != nil {
			return err
		}
		return assistant.CheckInstructions(want.Instructions)
	}
	l.write = func(ctx context.Context, want Content) (rewritten, error) {
		wctx, err := as(ctx, identity.ScopeAssistantWrite)
		if err != nil {
			return rewritten{}, err
		}
		next, err := s.p.Assistants.Update(wctx, a.ID, assistant.Change{Version: a.Version, DisplayName: &want.Name, Instructions: &want.Instructions})
		if err != nil {
			return rewritten{}, err
		}
		return rewritten{back: scoped(identity.ScopeAssistantWrite, func(ctx context.Context) error {
			_, err := s.p.Assistants.Update(ctx, a.ID, assistant.Change{Version: next.Version, DisplayName: &a.DisplayName, Instructions: &a.Instructions})
			return err
		})}, nil
	}
	return nil
}

// liveMembership is there while the assistant is in the channel, whoever
// added it.
func (s *Service) liveMembership(ctx context.Context, u *updating, st *step, part AppliedPart, l *live) error {
	st.preview.ChannelID = part.ID
	cctx, err := as(ctx, identity.ScopeChatWrite)
	if err != nil {
		return err
	}
	if _, err := s.p.Chat.Channel(cctx, part.ID); err != nil {
		return err
	}
	in, err := s.p.Chat.MembersAmong(cctx, part.ID, []uuid.UUID{u.choice.ID})
	if err != nil {
		return err
	}
	if len(in) == 0 {
		return errGone
	}
	l.kept, st.preview.AlreadyMember = true, true
	return nil
}

func (s *Service) liveSkill(ctx context.Context, u *updating, st *step, part AppliedPart, l *live) error {
	sctx, err := as(ctx, identity.ScopeSkillWrite)
	if err != nil {
		return err
	}
	now, err := s.p.Assistants.SkillParts().Contents(sctx, part.ID)
	if err != nil {
		return err
	}
	l.content = Content{Files: sortedFiles(now.Files)}
	st.files = filesOf(st.part.Fields)
	l.show = func(want Content) { st.preview.Skill = &SkillPreview{Files: want.Files} }
	l.refuses = func(Content) error { return s.maySkill(ctx, &u.plan, st) }
	l.write = func(ctx context.Context, _ Content) (rewritten, error) {
		wctx, err := as(ctx, identity.ScopeSkillWrite)
		if err != nil {
			return rewritten{}, err
		}
		skills, approves := s.p.Assistants.SkillParts(), st.preview.Skill.Approves
		digest, err := skills.Replace(wctx, part.ID, now.Digest, st.files)
		if err != nil {
			return rewritten{}, err
		}
		did := rewritten{approved: approves, back: scoped(identity.ScopeSkillWrite, func(ctx context.Context) error {
			was, err := skills.Replace(ctx, part.ID, digest, now.Files)
			if err != nil || !now.Approved {
				return err
			}
			return skills.Approve(ctx, part.ID, was)
		})}
		if approves {
			err = skills.Approve(wctx, part.ID, digest)
		}
		return did, err // files replaced and not approved are taken back too
	}
	return nil
}
