// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// ChannelChange is a change of a channel; nil fields stay as they are.
type ChannelChange struct {
	Name        *string
	Topic       *string
	Description *string
	Archived    *bool
	// Kind makes a public channel private; nothing else may change it.
	Kind *chat.Kind
	// Default makes every new member join the channel (admins, public
	// channels only).
	Default *bool
	// Assistant sets the assistant mode (admins of the workspace only).
	Assistant *chat.AssistantSetting
	// PostingMode, ReaderReactions and ReaderReplies set who writes here
	// (chat.Posting): owners and admins, never in a direct conversation.
	PostingMode     *chat.PostingMode
	ReaderReactions *bool
	ReaderReplies   *bool
	// LinkPreviews turns link previews of the links posted from now on
	// on or off (chat.Channel.LinkPreviews): owners and admins.
	LinkPreviews *bool
	// Autonomy sets the channel's own autonomy, the empty one to follow
	// the workspace's again (chat.Channel.Autonomy): owners and admins.
	Autonomy *identity.Autonomy
	// Was refuses the change (ErrConflict) once these moved (moved.go).
	Was *Named
}

// UpdateChannel renames, sets the topic or description, archives or
// unarchives a channel, makes it private, sets its posting mode and
// what its readers may (chat.Posting), or turns its link previews of new
// links on or off; owners and admins may.
// Making a public channel private is one way, as making it public would
// open its history to everyone. Only admins make a public channel a default
// one; made private it is none. Only they set the assistant mode.
func (s *Service) UpdateChannel(ctx context.Context, id uuid.UUID, change ChannelChange) (chat.ChannelView, error) {
	a, err := s.k.AccessTo(ctx, id)
	if err != nil {
		return chat.ChannelView{}, err
	}
	if err := a.Manage(); err != nil {
		return chat.ChannelView{}, err
	}
	if change.Kind != nil && *change.Kind == chat.KindPrivate && !a.Admin() {
		return s.updateLocked(ctx, a, change)
	}
	return s.update(ctx, a, change, nil)
}

// maxLockRounds bounds updateLocked: a round fails only when a group was
// linked between reading the links and locking the channel.
const maxLockRounds = 3

// errLinksMoved is a link that came after the groups were locked.
var errLinksMoved = errors.New("the channel's links changed")

// updateLocked makes the change while the channel's linked groups are locked
// (chat.Groups.LockGroups), group before channel as everywhere, so who
// manages them cannot change between linksStayPrivate's check and the
// links being kept under the caller's right, which the module checks
// again, locking the group, when it changes.
func (s *Service) updateLocked(ctx context.Context, a chat.Access, change ChannelChange) (chat.ChannelView, error) {
	for range maxLockRounds {
		ids, err := s.store.LinkedGroupIDs(ctx, a.Channel.ID)
		if err != nil {
			return chat.ChannelView{}, err
		}
		var view chat.ChannelView
		err = s.k.LockGroups(ctx, ids, func(ctx context.Context, locked map[uuid.UUID]chat.LockedGroup) error {
			view, err = s.update(ctx, a, change, &lockedLinks{ids: ids, groups: locked})
			return err
		})
		if !errors.Is(err, errLinksMoved) {
			return view, err
		}
	}
	return chat.ChannelView{}, fmt.Errorf("%w: the channel's groups changed meanwhile; try again", chat.ErrConflict)
}

// lockedLinks are the groups updateLocked holds: the ids it read and those of
// them that exist.
type lockedLinks struct {
	ids    []uuid.UUID
	groups map[uuid.UUID]chat.LockedGroup
}

// update makes the change in the channel's lock; locked are the linked
// groups locked when a non-admin makes the channel private.
func (s *Service) update(ctx context.Context, a chat.Access, change ChannelChange, locked *lockedLinks) (chat.ChannelView, error) {
	id := a.Channel.ID
	err := chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		// The change applies to the channel as it is now, locked, and is
		// checked again on it: a change read before a concurrent one (a
		// rename read while another made the channel private) would
		// otherwise write the old state back.
		was, err := relock(ctx, tx, &a)
		if err != nil {
			return err
		}
		before := a.Channel
		if a.Channel, err = change.apply(a, s); err != nil {
			return err
		}
		if was == chat.KindPublic && a.Channel.Kind == chat.KindPrivate {
			if err := linksStayPrivate(ctx, tx, a, locked); err != nil {
				return err
			}
		}
		if change.Assistant != nil {
			if a.Channel, err = s.withAssistant(ctx, tx, a, a.Channel, *change.Assistant); err != nil {
				return err
			}
		}
		if err := tx.UpdateChannel(ctx, a.Channel); err != nil {
			return err
		}
		if err := recordChanges(ctx, tx, a.Caller.UserID, before, a.Channel, s.k.Now()); err != nil {
			return err
		}
		return updated(ctx, tx, events, was, a.Channel)
	})
	if err != nil {
		return chat.ChannelView{}, err
	}
	s.k.Record(ctx, a.Caller, audit.ChannelUpdated, chat.ChannelTarget(id), change.details())
	return a.View(), nil
}

// LinkedGroupsError refuses making a channel private while groups are
// linked to it that the caller could not link to a private channel (ADR
// 0022): a link there needs an admin or someone who manages the group.
// They unlink those first, or an admin makes the change and the links
// stay. It is ErrConflict.
type LinkedGroupsError struct {
	GroupIDs []uuid.UUID
	Names    []string
}

func (e *LinkedGroupsError) Error() string {
	return fmt.Sprintf("%v: kind: unlink the groups the channel may not keep once private first: %s", chat.ErrConflict, strings.Join(e.Names, ", "))
}

// Unwrap makes it ErrConflict.
func (e *LinkedGroupsError) Unwrap() error { return chat.ErrConflict }

// linksStayPrivate checks, in the channel's lock (linking takes it too),
// that a non-admin making the channel private manages every linked
// group, as locked read it; errLinksMoved when a group was linked after.
func linksStayPrivate(ctx context.Context, tx Store, a chat.Access, locked *lockedLinks) error {
	if a.Admin() {
		return nil
	}
	if locked == nil {
		locked = &lockedLinks{}
	}
	ids, err := tx.LinkedGroupIDs(ctx, a.Channel.ID)
	if err != nil {
		return err
	}
	e := &LinkedGroupsError{}
	for _, id := range ids {
		g, ok := locked.groups[id]
		switch {
		case !slices.Contains(locked.ids, id):
			return errLinksMoved
		case !ok || g.Manager != a.Caller.UserID:
			e.GroupIDs = append(e.GroupIDs, id)
			e.Names = append(e.Names, cmp.Or(g.Name, id.String()))
		}
	}
	if len(e.GroupIDs) > 0 {
		return e
	}
	// The links stay under the caller's right as their groups' manager,
	// checked again when it goes.
	return tx.HoldLinksAsManager(ctx, a.Channel.ID, a.Caller.UserID)
}

// relock reads a's channel and the caller's membership again in tx, the
// channel locked, checks that the caller still manages it, and returns
// the kind it had.
func relock(ctx context.Context, tx Store, a *chat.Access) (chat.Kind, error) {
	c, err := tx.ChannelForUpdate(ctx, a.Channel.ID)
	if err != nil {
		return "", err
	}
	a.Channel, a.Member = c, nil
	m, err := tx.Member(ctx, c.ID, a.Caller.UserID)
	switch {
	case err == nil:
		a.Member = &m
	case !errors.Is(err, chat.ErrNotFound):
		return "", err
	}
	if !a.CanRead() {
		return "", chat.ErrNotFound
	}
	return c.Kind, a.Manage()
}

// updated announces a changed channel: to whoever reads it, to the public
// list when it was public, and, when it was made private, the end of the
// subscriptions of those who are no members.
func updated(ctx context.Context, tx Store, events *chat.Events, was chat.Kind, c chat.Channel) error {
	events.Add(chat.ChannelEvent(chat.ChannelUpdated, c.ID))
	if was == chat.KindPublic {
		events.Add(chat.Event{Type: chat.ChannelsChanged, Topic: chat.PublicChannels, ChannelID: c.ID})
	}
	if c.Kind == chat.KindPublic {
		return nil
	}
	if was == chat.KindPublic {
		events.Add(chat.ChannelEvent(chat.ChannelMadePrivate, c.ID))
	}
	members, err := tx.MembersOfChannel(ctx, c.ID)
	events.ToMembers(members)
	return err
}

// apply is the channel as the change leaves it, checked.
func (change ChannelChange) apply(a chat.Access, s *Service) (chat.Channel, error) {
	c, err := a.Channel, change.Was.moved(a.Channel)
	if err != nil {
		return chat.Channel{}, err
	}
	if change.Name != nil {
		if c.Name, err = chat.NormalizeChannelName(*change.Name); err != nil {
			return chat.Channel{}, err
		}
	}
	if change.Topic != nil {
		if c.Topic, err = chat.NormalizeTopic(*change.Topic); err != nil {
			return chat.Channel{}, err
		}
	}
	if change.Description != nil {
		if c.Description, err = chat.NormalizeDescription(*change.Description); err != nil {
			return chat.Channel{}, err
		}
	}
	if change.Archived != nil {
		c.ArchivedAt = nil
		if *change.Archived {
			now := s.k.Now()
			c.ArchivedAt = &now
		}
	}
	if change.Kind != nil {
		if c, err = withKind(c, *change.Kind); err != nil {
			return chat.Channel{}, err
		}
	}
	if c.Posting, err = change.posting(c.Posting); err != nil {
		return chat.Channel{}, err
	}
	if change.LinkPreviews != nil {
		c.LinkPreviews = *change.LinkPreviews
	}
	if c.Autonomy, err = change.autonomy(c.Autonomy); err != nil {
		return chat.Channel{}, err
	}
	if change.Default != nil {
		return withDefault(c, a, *change.Default)
	}
	return c, nil
}

// posting is p as the change leaves it, checked. A direct conversation
// never gets here (Access.Manage).
func (change ChannelChange) posting(p chat.Posting) (chat.Posting, error) {
	if m := change.PostingMode; m != nil {
		if *m != chat.PostingEveryone && *m != chat.PostingAnnouncement {
			return chat.Posting{}, fmt.Errorf("%w: postingMode: everyone or announcement", chat.ErrInvalidInput)
		}
		p.Mode = *m
	}
	if change.ReaderReactions != nil {
		p.ReaderReactions = *change.ReaderReactions
	}
	if change.ReaderReplies != nil {
		p.ReaderReplies = *change.ReaderReplies
	}
	return p, nil
}

// autonomy is the channel's own autonomy as the change leaves it: act,
// propose, or none to follow the workspace's.
func (change ChannelChange) autonomy(own identity.Autonomy) (identity.Autonomy, error) {
	a := change.Autonomy
	switch {
	case a == nil:
		return own, nil
	case *a != "" && !a.Valid():
		return "", fmt.Errorf("%w: autonomy: act, propose or workspace", chat.ErrInvalidInput)
	}
	return *a, nil
}

// withKind makes a public channel private, the one change of kind there is.
func withKind(c chat.Channel, kind chat.Kind) (chat.Channel, error) {
	switch {
	case kind == c.Kind:
		return c, nil
	case c.Kind == chat.KindPublic && kind == chat.KindPrivate:
		c.Kind, c.Default = chat.KindPrivate, false
		return c, nil
	case c.Kind == chat.KindPrivate && kind == chat.KindPublic:
		return chat.Channel{}, fmt.Errorf("%w: kind: a private channel stays private; making it public would open its history", chat.ErrConflict)
	default:
		return chat.Channel{}, fmt.Errorf("%w: kind: a public channel may become private, nothing else", chat.ErrInvalidInput)
	}
}

// withDefault makes c a default channel or no longer one; admins only,
// public channels only.
func withDefault(c chat.Channel, a chat.Access, on bool) (chat.Channel, error) {
	if !a.Admin() {
		return chat.Channel{}, fmt.Errorf("%w: only admins choose the default channels", chat.ErrForbidden)
	}
	if on && c.Kind != chat.KindPublic {
		return chat.Channel{}, fmt.Errorf("%w: default: only a public channel is a default one", chat.ErrInvalidInput)
	}
	c.Default = on
	return c, nil
}

// details names the fields a change set, and the archive, kind and
// default it chose; the name, topic and description themselves stay out
// of the audit log.
func (change ChannelChange) details() map[string]string {
	var fields []string
	d := map[string]string{}
	for _, f := range []struct {
		name string
		set  bool
	}{{"name", change.Name != nil}, {"topic", change.Topic != nil}, {"description", change.Description != nil}} {
		if f.set {
			fields = append(fields, f.name)
		}
	}
	if change.Archived != nil {
		fields = append(fields, "archived")
		d["archived"] = strconv.FormatBool(*change.Archived)
	}
	if change.Kind != nil {
		fields = append(fields, "kind")
		d["kind"] = string(*change.Kind)
	}
	if change.Default != nil {
		fields = append(fields, "default")
		d["default"] = strconv.FormatBool(*change.Default)
	}
	if change.PostingMode != nil {
		fields = append(fields, "postingMode")
		d["postingMode"] = string(*change.PostingMode)
	}
	for _, f := range []struct {
		name string
		to   *bool
	}{{"readerReactions", change.ReaderReactions}, {"readerReplies", change.ReaderReplies}, {"linkPreviews", change.LinkPreviews}} {
		if f.to != nil {
			fields = append(fields, f.name)
			d[f.name] = strconv.FormatBool(*f.to)
		}
	}
	if change.Autonomy != nil {
		fields = append(fields, "autonomy")
		d["autonomy"] = string(cmp.Or(*change.Autonomy, "workspace"))
	}
	if change.Assistant != nil {
		fields = append(fields, "assistantMode")
		d["assistantMode"] = string(change.Assistant.Mode)
		if change.Assistant.ObserverID != (uuid.UUID{}) {
			d["observer"] = change.Assistant.ObserverID.String()
		}
	}
	d["fields"] = strings.Join(fields, ",")
	return d
}
