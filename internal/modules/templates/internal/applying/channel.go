// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying

// The channel part (docs/explanation/templates.md, "Applying"): a new channel with its
// members and labels, first. Its guests' invitations are a step of their
// own, last (InviteGuests): an invitation creates access, so only an
// admin's browser session issues one (ADR 0009), and its link may be in
// no answer an Idempotency-Key keeps, as applying's is.

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/labels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// invites reports whether the caller may invite the guests: an
// admin in a browser session, never an API key.
func invites(p identity.Principal) bool { return p.ActsAsAdmin() && !p.ViaKey() }

// checkChannel fills a channel part's preview and checks, as the caller,
// the channel, its labels and its members.
func (s *Service) checkChannel(ctx context.Context, pl *plan, st *step) (error, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	fields := st.part.Fields
	text := func(name string) string { t, _ := fields[name].(string); return t }
	members, err := memberIDs(fields["members"], pl.applierID)
	if err != nil {
		return nil, err
	}
	pl.members[st.part.Index] = members
	st.channel = channels.NewChannel{Name: text("name"), Kind: chat.Kind(text("channelKind")), Topic: text("topic")}
	st.preview.Channel = &ChannelPreview{
		Name: st.channel.Name, Kind: st.channel.Kind, Topic: st.channel.Topic,
		Labels: distinct(texts(fields["labels"])), Members: members, Guests: distinct(texts(fields["guests"])), Invites: invites(p),
	}
	cctx, refused := as(ctx, identity.ScopeChatWrite)
	if refused != nil {
		return refused, nil
	}
	c, refused := s.p.NewChannels.CheckNewChannel(cctx, st.channel)
	if refused != nil {
		return refused, nil
	}
	st.preview.Channel.Name, st.preview.Channel.Topic = c.Name, c.Topic
	if pl.names[c.Name] {
		return fmt.Errorf("%w: another part creates a channel of this name", chat.ErrConflict), nil
	}
	pl.names[c.Name] = true
	if refused := s.checkLabels(cctx, st); refused != nil {
		return refused, nil
	}
	return s.p.NewChannels.CheckNewMembers(cctx, members, nil), nil
}

// checkLabels finds the part's labels by name, ignoring case as their
// names are unique; one the workspace does not have is a problem that
// names it. Creating a label is an admin's own act, not a template's.
func (s *Service) checkLabels(ctx context.Context, st *step) error {
	names := st.preview.Channel.Labels
	if len(names) == 0 {
		return nil
	}
	all, err := s.p.Labels.Labels(ctx)
	if err != nil {
		return err
	}
	byName := map[string]labels.Label{}
	for _, l := range all {
		byName[strings.ToLower(l.Name)] = l
	}
	var problems []templates.Problem
	for i, name := range names {
		l, ok := byName[strings.ToLower(name)]
		if !ok {
			problems = append(problems, definition.NewProblem("/parts/"+itoa(st.part.Index)+"/labels",
				definition.CodeUnknownLabel, workflows.Params{"name": name}))
			continue
		}
		names[i], st.labels = l.Name, append(st.labels, l.ID)
	}
	if len(problems) == 0 {
		return nil
	}
	st.preview.Refusal = &Refusal{Code: RefusedNotFound, Err: fmt.Errorf("%w: a label", chat.ErrNotFound), Problems: problems}
	return st.preview.Refusal.Err
}

// checkNewMembership checks a membership in the channel of the channel
// part at: the caller, its owner, adds the assistant after its members.
func (s *Service) checkNewMembership(ctx context.Context, pl *plan, st *step, at int) error {
	st.preview.ChannelPart = &at
	cctx, refused := as(ctx, identity.ScopeChatWrite)
	if refused != nil {
		return refused
	}
	if pl.choice.ID == (uuid.UUID{}) {
		return nil // a new assistant is the caller's or the organization's
	}
	if slices.Contains(pl.members[at], pl.choice.ID) {
		st.preview.AlreadyMember = true
		return nil
	}
	return s.p.NewChannels.CheckNewMembers(cctx, []uuid.UUID{pl.choice.ID}, pl.members[at])
}

// createChannel creates the channel, adds its members and puts its
// labels on. Once the channel exists, a failure returns how to take it
// back too.
func (s *Service) createChannel(ctx context.Context, pl plan, st step, part AppliedPart) (AppliedPart, func(context.Context) error, error) {
	cctx, err := as(ctx, identity.ScopeChatWrite)
	if err != nil {
		return part, nil, err
	}
	c, err := s.p.NewChannels.CreateChannel(cctx, st.channel)
	if err != nil {
		return part, nil, err
	}
	// The hash is kept, and one of a few addresses can be guessed.
	content := maps.Clone(st.part.Fields)
	delete(content, "guests")
	part.ID, part.Created, part.Hash = c.ID, true, hashOf(content)
	back := scoped(identity.ScopeChatWrite, func(ctx context.Context) error { return s.p.NewChannels.Discard(ctx, c.ID) })
	for _, id := range pl.members[st.part.Index] {
		if _, err := s.p.NewChannels.AddMember(cctx, c.ID, id); err != nil {
			return part, back, err
		}
	}
	for _, id := range st.labels {
		if err := s.p.Labels.Add(cctx, c.ID, id); err != nil {
			return part, back, err
		}
	}
	return part, back, nil
}

// named puts the id of the channel st created into the steps that have
// it as their place.
func (s *Service) named(pl plan, st step, id uuid.UUID) error {
	name, _ := pl.def.Parts[st.part.Index]["as"].(string)
	if name == "" {
		return nil
	}
	pl.created[name] = id
	parts, problems := s.render(pl)
	if len(problems) > 0 { // its id may be longer than the name it stood for
		return fmt.Errorf("%w: %s", chat.ErrInvalidInput, problems[0].Message)
	}
	for i := range pl.steps {
		pl.steps[i].part = parts[i]
		if at := pl.steps[i].preview.ChannelPart; at != nil && *at == st.part.Index {
			pl.steps[i].preview.ChannelID = id
		}
	}
	return nil
}

// guests are the addresses of pl's guests by their channel part's index.
func (pl plan) guests() map[int][]string {
	out := map[int][]string{}
	for _, st := range pl.steps {
		if c := st.preview.Channel; c != nil && len(c.Guests) > 0 {
			out[st.part.Index] = c.Guests
		}
	}
	return out
}

// InviteGuests invites addresses as guests of the channel that part, an
// index in the definition, of the applied template id created, and of no
// other, and keeps the invitations' ids. Each address has its own outcome.
func (s *Service) InviteGuests(ctx context.Context, id uuid.UUID, part int, addresses []string) ([]invitations.InviteResult, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	if !invites(p) {
		return nil, identity.ErrForbidden
	}
	a, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(a.Parts, func(p AppliedPart) bool { return p.Index == part && p.Kind == definition.KindChannel })
	if i < 0 {
		return nil, templates.ErrNotFound
	}
	results, err := s.p.Invitations.Invites(ctx, guestRows(addresses, a.Parts[i].ID))
	if err != nil {
		return nil, err
	}
	var ids []uuid.UUID
	for _, r := range results {
		if r.Err == nil {
			ids = append(ids, r.Issued.Invite.ID)
		}
	}
	if len(ids) == 0 {
		return results, nil
	}
	// The invitations are issued and their links are in this answer alone:
	// failing to keep their ids, or a canceled request, must not lose them.
	if err := s.p.Store.AddInvitations(context.WithoutCancel(ctx), a.ID, part, ids, a.event()); err != nil {
		s.p.Logger.ErrorContext(ctx, "keep an applied template's invitations", "applied_id", a.ID, "error", err)
	}
	return results, nil
}

// WithInvitations are parts with ids added to the invitations of the
// channel part with index part.
func WithInvitations(parts []AppliedPart, part int, ids []uuid.UUID) []AppliedPart {
	for i := range parts {
		if parts[i].Index == part && parts[i].Kind == definition.KindChannel {
			parts[i].Invitations = slices.Concat(parts[i].Invitations, ids)
		}
	}
	return parts
}

// guestRows invite each address as a guest of the channel alone, for as
// long as a guest invitation lasts by default.
func guestRows(addresses []string, channel uuid.UUID) []invitations.InviteRequest {
	rows := make([]invitations.InviteRequest, len(addresses))
	for i, address := range addresses {
		rows[i] = invitations.InviteRequest{
			Email: address, Role: identity.RoleGuest, Guest: invitations.GuestTerms{ChannelIDs: []uuid.UUID{channel}},
		}
	}
	return rows
}

// memberIDs are the accounts of a rendered members field, each once and
// without the caller, who owns the channel.
func memberIDs(v any, caller uuid.UUID) ([]uuid.UUID, error) {
	out := []uuid.UUID{}
	for _, s := range texts(v) {
		id, err := uuid.Parse(s)
		if err != nil {
			return nil, fmt.Errorf("%w: members: %w", templates.ErrInvalidInput, err)
		}
		if id != caller && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out, nil
}

// texts are the texts of a rendered list.
func texts(v any) []string {
	items, _ := v.([]any)
	out := make([]string, 0, len(items))
	for _, item := range items {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// distinct are the trimmed texts of list, one that differs only in case
// once.
func distinct(list []string) []string {
	out := make([]string, 0, len(list))
	seen := map[string]bool{}
	for _, s := range list {
		s = strings.TrimSpace(s)
		if key := strings.ToLower(s); !seen[key] {
			seen[key] = true
			out = append(out, s)
		}
	}
	return out
}
