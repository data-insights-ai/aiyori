// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package steps

import (
	"context"
	"errors"
	"maps"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/imports"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/importing"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/mattermost"
)

// apply imports one checked line. Lines of other teams, roles, schemes
// and system messages carry nothing for this organization and pass
// without a word.
func (w *worker) apply(ctx context.Context, l Line) error {
	switch {
	case l.Channel != nil:
		return w.channel(ctx, *l.Channel)
	case l.User != nil:
		return w.user(ctx, *l.User)
	case l.Bot != nil:
		return w.bot(ctx, *l.Bot)
	case l.Post != nil:
		return w.post(ctx, *l.Post)
	case l.DirectChannel != nil:
		return w.directChannel(ctx, *l.DirectChannel)
	case l.DirectPost != nil:
		return w.directPost(ctx, *l.DirectPost)
	case l.Emoji != nil:
		return w.emoji(ctx, *l.Emoji)
	}
	return nil
}

func (w *worker) by() uuid.UUID {
	if w.r.CreatedBy == nil {
		return uuid.UUID{}
	}
	return *w.r.CreatedBy
}

func (w *worker) channel(ctx context.Context, c mattermost.Channel) error {
	if c.Team != w.r.Team {
		return nil
	}
	id := objectID(w.r.Namespace(), imports.KindChannel, c.Name)
	in := importing.ImportedChannel{ID: id, Name: c.Name, Private: c.Private(), Topic: c.Header, Description: c.Purpose,
		CreatedBy: w.by(), CreatedAt: w.s.p.Now()}
	if in.Description == "" && c.DisplayName != c.Name {
		in.Description = c.DisplayName
	}
	if c.DeletedAt > 0 {
		at := millis(c.DeletedAt)
		in.ArchivedAt = &at
	}
	created, err := w.s.p.Chats.ImportChannel(ctx, in)
	if errors.Is(err, chat.ErrConflict) {
		w.problem(imports.SkipInvalid) // no free name left
		return nil
	}
	if err != nil {
		return err
	}
	if created {
		w.counts.Channels++
	}
	w.channels[c.Name], w.created = id, nil // ours reads them again
	return w.put(ctx, imports.KindChannel, c.Name, id)
}

func (w *worker) put(ctx context.Context, kind, key string, id uuid.UUID) error {
	return w.s.p.Store.PutObject(ctx, imports.Object{Namespace: w.r.Namespace(), Kind: kind, Key: key, TargetID: id, RunID: w.r.ID})
}

// memberships adds the person to the channels of the archive this run
// created, as an owner where the archive says so and they may own one
// (Mapping.MayOwn). A channel an earlier run created gets nobody: it is
// the workspace's now, and its owners choose its members.
func (w *worker) memberships(ctx context.Context, id uuid.UUID, username string, channels []mattermost.UserChannel) error {
	names := make([]string, len(channels))
	for i, c := range channels {
		names[i] = c.Name
	}
	if err := w.resolveChannels(ctx, names); err != nil {
		return err
	}
	ours, err := w.ours(ctx)
	if err != nil {
		return err
	}
	mayOwn, err := w.s.p.Mapping.MayOwn(ctx, w.r.ID, username)
	if err != nil {
		return err
	}
	var favorites []uuid.UUID
	var notify []override
	for _, c := range channels {
		channelID, ok := w.channels[c.Name]
		if !ok {
			w.problem(imports.SkipUnknownChannel)
			continue
		}
		if !ours[channelID] {
			continue
		}
		member := importing.ImportedMember{UserID: id, Owner: c.Admin() && mayOwn}
		if _, err := w.s.p.Chats.ImportMembers(ctx, channelID, []importing.ImportedMember{member}, w.s.p.Now()); err != nil {
			return err
		}
		notify = append(notify, override{userID: id, channelID: channelID, username: username, notify: c.NotifyProps})
		if c.Favorite {
			favorites = append(favorites, channelID)
		}
	}
	if err := w.s.p.Chats.ImportFavorites(ctx, id, favorites); err != nil {
		return err
	}
	return w.overrides(ctx, notify)
}

func (w *worker) bot(ctx context.Context, b mattermost.Bot) error {
	if !slices.Contains(w.r.ConfirmedBots, b.Username) {
		return nil
	}
	if err := w.resolve(ctx, []string{b.Username}); err != nil {
		return err
	}
	if known, ok := w.people[b.Username]; ok {
		return w.avatarOnce(ctx, known, b.Username+"/avatar", b.ProfileImage)
	}
	name := b.DisplayName
	if name == "" {
		name = b.Username
	}
	id := objectID(w.r.Namespace(), imports.KindPerson, b.Username, w.r.ID.String())
	// Its id names this run: an account of it that the records miss was
	// made by a step that stopped, and counts as made.
	err := w.s.p.People.ImportBot(ctx, id, name, w.by())
	if errors.Is(err, identity.ErrInvalidInput) {
		w.problem(imports.SkipInvalid)
		return nil
	}
	if err != nil {
		return err
	}
	w.counts.Bots++
	w.people[b.Username] = id
	if err := w.put(ctx, imports.KindPerson, b.Username, id); err != nil {
		return err
	}
	return w.avatarOnce(ctx, id, b.Username+"/avatar", b.ProfileImage)
}

// resolve looks up the people of usernames this step does not know yet.
func (w *worker) resolve(ctx context.Context, usernames []string) error {
	return w.lookup(ctx, imports.KindPerson, usernames, w.people)
}

func (w *worker) resolveChannels(ctx context.Context, names []string) error {
	return w.lookup(ctx, imports.KindChannel, names, w.channels)
}

func (w *worker) lookup(ctx context.Context, kind string, keys []string, known map[string]uuid.UUID) error {
	var missing []string
	for _, k := range keys {
		if _, ok := known[k]; !ok && !slices.Contains(missing, k) {
			missing = append(missing, k)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	found, err := w.s.p.Store.Objects(ctx, w.r.Namespace(), kind, missing)
	maps.Copy(known, found)
	return err
}

// unknown is why a username has no account: a bot no admin confirmed,
// or a person who is not of this organization.
func (w *worker) unknown(username string) imports.Skip {
	if slices.ContainsFunc(w.r.Bots, func(b imports.Bot) bool { return b.Username == username }) {
		return imports.SkipBotNotConfirmed
	}
	return imports.SkipUnknownPerson
}

// directChannel makes a conversation, puts it into the favorites of those
// of its members who had it there and brings their notification
// overrides for it over.
func (w *worker) directChannel(ctx context.Context, d mattermost.DirectChannel) error {
	id, err := w.direct(ctx, d.Usernames())
	if err != nil || id == (uuid.UUID{}) {
		return err
	}
	for _, by := range w.known(d.FavoritedBy) {
		if err := w.s.p.Chats.ImportFavorites(ctx, by, []uuid.UUID{id}); err != nil {
			return err
		}
	}
	var notify []override
	for _, p := range d.Participants {
		if member, ok := w.people[p.Username]; ok {
			notify = append(notify, override{userID: member, channelID: id, username: p.Username, notify: p.NotifyProps})
		}
	}
	return w.overrides(ctx, notify)
}

// direct returns the conversation of usernames, made when they have none;
// false when one of them has no account here.
func (w *worker) direct(ctx context.Context, usernames []string) (uuid.UUID, error) {
	if err := w.resolve(ctx, usernames); err != nil {
		return uuid.UUID{}, err
	}
	ids := make([]uuid.UUID, 0, len(usernames))
	for _, u := range usernames {
		id, ok := w.people[u]
		if !ok {
			w.problem(w.unknown(u))
			return uuid.UUID{}, nil
		}
		ids = append(ids, id)
	}
	id, created, err := w.s.p.Chats.ImportDirect(ctx, ids, w.by(), w.s.p.Now())
	if err != nil {
		return uuid.UUID{}, err
	}
	if created {
		w.counts.Conversations++
	}
	return id, w.put(ctx, imports.KindDirect, membersKey(ids), id)
}

func (w *worker) post(ctx context.Context, p mattermost.Post) error {
	if p.Team != w.r.Team {
		return nil
	}
	if err := w.resolveChannels(ctx, []string{p.Channel}); err != nil {
		return err
	}
	channelID, ok := w.channels[p.Channel]
	if !ok {
		w.problem(imports.SkipUnknownChannel)
		return nil
	}
	return w.thread(ctx, channelID, imports.KindChannel+":"+p.Channel, p.Reply, p.Replies, mattermost.Followers(p.ThreadFollowers))
}

func (w *worker) directPost(ctx context.Context, p mattermost.DirectPost) error {
	channelID, err := w.direct(ctx, p.ChannelMembers)
	if err != nil || channelID == (uuid.UUID{}) {
		return err
	}
	return w.thread(ctx, channelID, imports.KindDirect+":"+channelID.String(), p.Reply, p.Replies, mattermost.Followers(p.ThreadFollowers))
}

// ours are the channels this run created, read once: a step that runs
// again finds those it created before it stopped.
func (w *worker) ours(ctx context.Context) (map[uuid.UUID]bool, error) {
	if w.created != nil {
		return w.created, nil
	}
	ids, err := w.s.p.Store.RunObjects(ctx, w.r.Namespace(), imports.KindChannel, w.r.ID)
	if err != nil {
		return nil, err
	}
	w.created = make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		w.created[id] = true
	}
	return w.created, nil
}
