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
	"log/slog"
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
	part.ID, part.Created = c.ID, true
	back := scoped(identity.ScopeChatWrite, func(ctx context.Context) error { return s.p.NewChannels.DiscardChannel(ctx, c.ID) })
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

// named puts the id of what st created into the steps that name it: a
// channel, a data set, or an assistant's direct conversation with the
// caller, which it opens. One named already stays.
func (s *Service) named(ctx context.Context, pl plan, st step, id uuid.UUID) error {
	name, _ := pl.def.Parts[st.part.Index]["as"].(string)
	if _, there := pl.known.Created[name]; there || name == "" {
		return nil
	}
	if st.part.Kind == definition.KindAgent {
		cctx, err := as(ctx, identity.ScopeChatWrite)
		if err != nil {
			return err
		}
		direct, err := s.p.NewChannels.OpenDirect(cctx, []uuid.UUID{id})
		if err != nil {
			return err
		}
		id = direct.ID
	}
	pl.known.Created[name] = id
	if c := st.preview.Channel; c != nil {
		pl.known.Channels[id] = c.Name
	}
	for i := range pl.steps {
		if at := pl.steps[i].preview.ChannelPart; at != nil && *at == st.part.Index {
			pl.steps[i].preview.ChannelID = id
		}
	}
	return s.again(pl)
}

// again renders pl's steps with what is known by now.
func (s *Service) again(pl plan) error {
	parts, problems := s.render(pl)
	if len(problems) > 0 { // an id may be longer than the name it stood for
		return fmt.Errorf("%w: %s", chat.ErrInvalidInput, problems[0].Message)
	}
	for i := range pl.steps {
		pl.steps[i].part = parts[i]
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

// InviteGuests invites guests, the addresses by a channel part's index in
// the definition, to the channels those parts of the applied template id
// created, and to no other, and keeps the invitations' ids. An address
// gets one invitation for all its channels, as a second would revoke the
// first, and its own outcome.
func (s *Service) InviteGuests(ctx context.Context, id uuid.UUID, guests map[int][]string) ([]invitations.InviteResult, error) {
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
	if err := s.free(a); err != nil { // which would not keep the invitations' ids
		return nil, err
	}
	rows, err := guestRows(a, guests)
	if err != nil {
		return nil, err
	}
	results, err := s.inviteAll(ctx, rows)
	if err != nil {
		return nil, err
	}
	issued := map[uuid.UUID][]uuid.UUID{}
	for i, r := range results {
		if r.Err != nil {
			continue
		}
		for _, channel := range rows[i].Guest.ChannelIDs {
			issued[channel] = append(issued[channel], r.Issued.Invite.ID)
		}
	}
	if len(issued) == 0 {
		return results, nil
	}
	// The invitations are issued and their links are in this answer alone:
	// failing to keep their ids, or a canceled request, must not lose them.
	if err := s.p.Store.AddInvitations(context.WithoutCancel(ctx), a.ID, issued, a.event()); err != nil {
		s.p.Logger.LogAttrs(ctx, slog.LevelError, "keep an applied template's invitations", slog.String("applied_id", a.ID.String()), slog.Any("error", err))
	}
	return results, nil
}

// inviteAll invites rows, as many at once as identity takes. Once a first
// call went through, a later one's failure is its rows' outcome, so that
// the links issued before it are not lost.
func (s *Service) inviteAll(ctx context.Context, rows []invitations.InviteRequest) ([]invitations.InviteResult, error) {
	var results []invitations.InviteResult
	for some := range slices.Chunk(rows, invitations.MaxInvites) {
		out, err := s.p.Invitations.Invites(ctx, some)
		if err != nil && len(results) == 0 {
			return nil, err
		}
		if err != nil {
			out = make([]invitations.InviteResult, len(some))
			for i, row := range some {
				out[i] = invitations.InviteResult{Email: row.Email, Err: err}
			}
		}
		results = append(results, out...)
	}
	return results, nil
}

// WithInvitations are parts with the ids issued for a channel added to
// the invitations of the part that created it.
func WithInvitations(parts []AppliedPart, issued map[uuid.UUID][]uuid.UUID) []AppliedPart {
	for i := range parts {
		if parts[i].Kind == definition.KindChannel {
			parts[i].Invitations = slices.Concat(parts[i].Invitations, issued[parts[i].ID])
		}
	}
	return parts
}

// guestRows invite each address once, as a guest of the channels it is
// listed at alone, for as long as a guest invitation lasts by default. A
// part that created no channel is templates.ErrNotFound.
func guestRows(a Applied, guests map[int][]string) ([]invitations.InviteRequest, error) {
	var rows []invitations.InviteRequest
	for _, part := range slices.Sorted(maps.Keys(guests)) {
		at := slices.IndexFunc(a.Parts, func(p AppliedPart) bool { return p.Index == part && p.Kind == definition.KindChannel && !p.Obsolete })
		if at < 0 {
			return nil, templates.ErrNotFound
		}
		for _, address := range distinct(guests[part]) {
			row := slices.IndexFunc(rows, func(r invitations.InviteRequest) bool { return strings.EqualFold(r.Email, address) })
			if row < 0 {
				row = len(rows)
				rows = append(rows, invitations.InviteRequest{Email: address, Role: identity.RoleGuest})
			}
			rows[row].Guest.ChannelIDs = append(rows[row].Guest.ChannelIDs, a.Parts[at].ID)
		}
	}
	return rows, nil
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
