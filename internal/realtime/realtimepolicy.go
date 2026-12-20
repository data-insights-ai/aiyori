// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package realtime

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"time"
	"uuid"

	kitcentrifuge "github.com/bds421/rho-kit/realtime/centrifuge/v2"
	"github.com/bds421/rho-kit/security/v2/jwtutil"
	gocentrifuge "github.com/centrifugal/centrifuge"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// binding is what a connection's token says beyond its account: the API key
// it was issued to (zero for a browser session), the browser session (zero
// for a key) and, for a key limited to channels, those channels. It lives
// in the connection's context.
type binding struct {
	key     uuid.UUID
	session uuid.UUID
	reach   identity.Principal
	// admitted says the connection's admission read guest, whether the
	// account is a guest, which the subscribe rule then uses instead of
	// asking identity. It fails closed: an account only ever leaves the
	// guests (SetRole refuses to make a member a guest, accounts/roles.go),
	// which a stale true only makes stricter, and role.changed reconnects
	// the account anyway. A refresh cannot replace it, as the kit keeps the
	// connection's context; should a member ever become a guest, that
	// change must reconnect the account, as role.changed does now.
	admitted, guest bool
}

type bindingKey struct{}

// bindingOf reads a token's binding. A claim that does not parse refuses
// the connection rather than reaching everything.
func bindingOf(claims jwtutil.Claims) (binding, error) {
	var b binding
	var err error
	if b.key, err = idClaim(claims, keyClaim); err != nil {
		return binding{}, err
	}
	if b.session, err = idClaim(claims, sessionClaim); err != nil {
		return binding{}, err
	}
	raw, ok := claims.StringClaim(ChannelsClaim)
	if !ok {
		return b, nil
	}
	for item := range strings.SplitSeq(raw, ",") {
		id, err := uuid.Parse(item)
		if err != nil {
			return binding{}, errNotSubscribable
		}
		b.reach.Channels = append(b.reach.Channels, id)
	}
	return b, nil
}

// same reports whether two bindings name the same key and channels.
func (b binding) same(o binding) bool {
	sorted := func(ids []uuid.UUID) []uuid.UUID {
		ids = slices.Clone(ids)
		slices.SortFunc(ids, func(x, y uuid.UUID) int { return bytes.Compare(x[:], y[:]) })
		return ids
	}
	return b.key == o.key && b.session == o.session && slices.Equal(sorted(b.reach.Channels), sorted(o.reach.Channels))
}

// idClaim reads an optional id claim; one that does not parse, or the zero
// id, refuses the connection.
func idClaim(claims jwtutil.Claims, name string) (uuid.UUID, error) {
	raw, ok := claims.StringClaim(name)
	if !ok {
		return uuid.UUID{}, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil || id == (uuid.UUID{}) {
		return uuid.UUID{}, errNotSubscribable
	}
	return id, nil
}

// viaKey reports whether the token was issued to an API key.
func (b binding) viaKey() bool { return b.key != (uuid.UUID{}) }

// bindingFrom is the binding of a connection's context.
func bindingFrom(ctx context.Context) binding {
	b, _ := ctx.Value(bindingKey{}).(binding)
	return b
}

// keyConnection reports whether a connection's token was a key's: it counts
// for no presence (presence.go).
func keyConnection(ctx context.Context) bool { return bindingFrom(ctx).viaKey() }

// reachOf is the channel limit of a connection: its Reaches and Limited
// answer as for the key that asked for the token.
func reachOf(ctx context.Context) identity.Principal { return bindingFrom(ctx).reach }

// admits checks what connecting and every refresh need, in one read of
// identity (Service.Admit): the account still signs in (enabled, a guest
// before its end), a key's token's key still works and a session's
// token's session still signs in. It returns b with whether the account
// is a guest.
func (r readers) admits(ctx context.Context, user uuid.UUID, b binding) (binding, error) {
	guest, err := r.admit(ctx, user, b.key, b.session)
	if err != nil {
		return binding{}, errNotSubscribable
	}
	b.admitted, b.guest = true, guest
	return b, nil
}

// connectPolicy refuses a credential at MaxConnections on this replica, a
// disabled account and a token of a key that no longer works or of a
// session that ended, and keeps the token's binding in the connection's
// context for subscribeRule and presence.
func (r readers) connectPolicy(ctx context.Context, e gocentrifuge.ConnectEvent, claims jwtutil.Claims) (kitcentrifuge.ConnectionPolicyReply, error) {
	b, err := bindingOf(claims)
	if err != nil {
		return kitcentrifuge.ConnectionPolicyReply{}, err
	}
	credential := b.credential(claims.Subject)
	if r.slots != nil && !r.slots.reserve(claims.Subject, credential, e.ClientID, time.Now()) {
		return kitcentrifuge.ConnectionPolicyReply{}, errNotSubscribable
	}
	// One read of identity and one of chat, side by side: whether the
	// credential still signs in and whether the account is a guest, and its
	// head topics. With the account's own topic they are read here once: no
	// subscribe of the client asks for them.
	user, err := uuid.Parse(claims.Subject)
	var heads []uuid.UUID
	if err == nil {
		heads, b, err = r.admitWithHeads(ctx, user, b)
	}
	if err != nil {
		if r.slots != nil {
			r.slots.release(credential, e.ClientID)
		}
		return kitcentrifuge.ConnectionPolicyReply{}, errNotSubscribable
	}
	return kitcentrifuge.ConnectionPolicyReply{Context: context.WithValue(ctx, bindingKey{}, b), Subscriptions: ownTopics(user, b, heads)}, nil
}

// refreshPolicy takes a new token on an open connection under the connect
// rules, and only one with the connection's binding: a session's token does
// not turn it into a key's, and a key keeps its key and its channels. The
// kit has checked that the account is the same.
func (r readers) refreshPolicy(
	ctx context.Context, c kitcentrifuge.Connection, _ gocentrifuge.RefreshEvent, claims jwtutil.Claims,
) (kitcentrifuge.ConnectionPolicyReply, error) {
	b, err := bindingOf(claims)
	if err != nil || !b.same(bindingFrom(ctx)) {
		return kitcentrifuge.ConnectionPolicyReply{}, errNotSubscribable
	}
	user, err := uuid.Parse(claims.Subject)
	if err != nil {
		return kitcentrifuge.ConnectionPolicyReply{}, errNotSubscribable
	}
	// The guest flag the admission reads is not kept: the kit keeps the
	// connection's context on a refresh, and the binding's flag fails
	// closed (binding.admitted).
	if _, err := r.admits(ctx, user, b); err != nil {
		return kitcentrifuge.ConnectionPolicyReply{}, err
	}
	// The head topics follow the person's large conversations as they are
	// now, and the people it watches show what it may see of them now. Should chat not answer, they stay as they are until the next
	// refresh.
	if r.heads != nil {
		followHeads(c, r.headsRead(ctx, c))
	}
	if r.regrant != nil {
		go r.regrant(context.WithoutCancel(ctx), c)
	}
	return kitcentrifuge.ConnectionPolicyReply{}, nil
}

// readers is what the subscribe check asks: whether an account is enabled
// (identity) and whether it may read a conversation (chat).
type readers struct {
	active func(ctx context.Context, ids []uuid.UUID) error
	// admit tells whether an account and the key or session of its token
	// (a zero id for none) still sign in, and whether it is a guest, in
	// one read (identity).
	admit    func(ctx context.Context, user, key, session uuid.UUID) (guest bool, err error)
	readable func(ctx context.Context, userID, channelID uuid.UUID) error
	// heads lists the conversations whose head topic a connection of the
	// account follows, within reach when it is set (chat); nil has none.
	heads func(ctx context.Context, userID uuid.UUID, reach []uuid.UUID) ([]uuid.UUID, error)
	// guests returns those of ids that are guests (identity).
	guests func(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
	// budget takes one subscribe of a credential (realtimelimits.go); nil
	// has no limit.
	budget func(ctx context.Context, credential string) error
	// overrun ends the connection of a subscribe past the budget.
	overrun func(user, client string)
	// slots holds each credential to MaxConnections on this replica; nil
	// has no limit.
	slots *slots
	// regrant reads again what a connection may see of whom it watches
	// (watching.go); nil does nothing.
	regrant func(ctx context.Context, c kitcentrifuge.Connection)
}

// subscribeRule allows an enabled account its own user channel, the public
// channel list, the directory and every conversation it may read;
// nothing else. A connection of a key limited
// to channels (reachOf) gets only the conversations among them and the
// directory: every member reads that, and it names no channel, while the
// user channel and the public list name other channels. A guest (docs/explanation/guests.md) gets its user channel and the conversations it is in: the public
// list and the directory speak of the whole workspace, and chat reads it
// no public conversation.
func (r readers) subscribeRule(ctx context.Context, e kitcentrifuge.ChannelAuthEvent) error {
	user, err := uuid.Parse(e.UserID)
	if err != nil {
		return errNotSubscribable
	}
	if outOfReach(ctx, e.Channel) {
		return errNotSubscribable
	}
	if err := r.spend(ctx, user, e.ClientID); err != nil {
		return err
	}
	if err := r.active(ctx, []uuid.UUID{user}); err != nil {
		return errNotSubscribable
	}
	return r.topicRule(ctx, user, e.Channel)
}

// topicRule is subscribeRule's answer for an enabled account's topic.
func (r readers) topicRule(ctx context.Context, user uuid.UUID, topic string) error {
	kind, rest, _ := strings.Cut(topic, ":")
	reach := reachOf(ctx)
	workspace := topic == chat.PublicChannels || topic == identity.DirectoryTopic
	if workspace && r.guest(ctx, user) {
		return errNotSubscribable
	}
	switch {
	case reach.Limited() && kind != "channel" && topic != identity.DirectoryTopic:
		return errNotSubscribable
	case workspace:
		return nil
	case kind == "user" && rest == user.String():
		return nil
	case kind == "channel":
		return r.conversationRule(ctx, user, rest)
	}
	return errNotSubscribable
}

// conversationRule allows a conversation the account reads, within its
// key's channels.
func (r readers) conversationRule(ctx context.Context, user uuid.UUID, channel string) error {
	id, err := uuid.Parse(channel)
	if err != nil || !reachOf(ctx).Reaches(id) || r.readable(ctx, user, id) != nil {
		return errNotSubscribable
	}
	return nil
}

// guest reports whether the account is a guest, as the connection's
// admission read it, or else as identity says; an error counts as one,
// which refuses.
func (r readers) guest(ctx context.Context, user uuid.UUID) bool {
	if b := bindingFrom(ctx); b.admitted {
		return b.guest
	}
	guests, err := r.guests(ctx, []uuid.UUID{user})
	return err != nil || len(guests) > 0
}

// admitWithHeads admits a connection (admits) and reads its head topics
// (headsOf) at once, so connecting waits for one round trip to the
// database: identity and chat each read their own schema.
func (r readers) admitWithHeads(ctx context.Context, user uuid.UUID, b binding) ([]uuid.UUID, binding, error) {
	var heads []uuid.UUID
	var headsErr error
	read := make(chan struct{})
	go func() {
		defer close(read)
		heads, headsErr = r.headsOf(ctx, user, b)
	}()
	admitted, err := r.admits(ctx, user, b)
	<-read
	if err != nil {
		return nil, binding{}, err
	}
	return heads, admitted, headsErr
}
