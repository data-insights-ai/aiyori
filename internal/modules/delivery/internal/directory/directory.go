// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package directory answers the delivery module's questions for a push or
// a mail (delivery.Directory) with identity and chat.
package directory

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
)

// Directory implements delivery.Directory, acting as the person so they
// see names of what they may read only.
type Directory struct {
	People    *people.Service
	Chats     Chats
	Workspace Workspace
	Logos     Logos
}

// Workspace reads the workspace's settings (identity's core).
type Workspace interface {
	Workspace(ctx context.Context) (identity.Workspace, error)
}

// Logos is the workspace's logo for a mail (identity's pictures).
type Logos interface {
	MailLogo(ctx context.Context, version time.Time) ([]byte, error)
}

// Brand implements delivery.Directory: the workspace's name and its logo
// for a mail, none when it has no logo.
func (d Directory) Brand(ctx context.Context) (delivery.Brand, error) {
	w, err := d.Workspace.Workspace(ctx)
	if err != nil {
		return delivery.Brand{}, err
	}
	if w.LogoUpdatedAt == nil {
		return delivery.Brand{Name: w.Name}, nil
	}
	logo, err := d.Logos.MailLogo(ctx, *w.LogoUpdatedAt)
	if errors.Is(err, identity.ErrNotFound) { // removed since the settings were read
		return delivery.Brand{Name: w.Name}, nil
	}
	return delivery.Brand{Name: w.Name, Logo: logo}, err
}

// Chats is what the directory reads of chat: the channels a person reads
// and their members (chat's core with its channels part).
type Chats interface {
	Channels(ctx context.Context, ids []uuid.UUID) ([]chat.ChannelView, error)
	MemberIDs(ctx context.Context, channelID uuid.UUID) ([]uuid.UUID, error)
}

// Contact implements delivery.Directory.
func (d Directory) Contact(ctx context.Context, userID uuid.UUID) (delivery.Contact, error) {
	u, language, err := d.People.Recipient(ctx, userID)
	if errors.Is(err, identity.ErrNotFound) {
		return delivery.Contact{}, fmt.Errorf("%w: %w", delivery.ErrNotFound, err)
	}
	return delivery.Contact{Email: u.Email, Language: language, Role: u.Role}, err
}

// Language implements delivery.Directory.
func (d Directory) Language(ctx context.Context, userID uuid.UUID) (string, error) {
	return d.People.LanguageOf(ctx, userID)
}

// Places implements delivery.Directory: a channel is "#name", a direct
// conversation the names of its other people.
func (d Directory) Places(ctx context.Context, userID uuid.UUID, channelIDs []uuid.UUID) (map[uuid.UUID]string, error) {
	as, err := d.as(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]string, len(channelIDs))
	for part := range slices.Chunk(channelIDs, channels.MaxChannelLookup) {
		views, err := d.Chats.Channels(as, part)
		if err != nil {
			return nil, err
		}
		for _, v := range views {
			if out[v.ID], err = d.name(as, userID, v); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func (d Directory) name(as context.Context, me uuid.UUID, v chat.ChannelView) (string, error) {
	if v.Kind != chat.KindDirect {
		return "#" + v.Name, nil
	}
	members, err := d.Chats.MemberIDs(as, v.ID)
	if err != nil {
		return "", err
	}
	others := slices.DeleteFunc(members, func(id uuid.UUID) bool { return id == me })
	if len(others) == 0 {
		return "", nil
	}
	people, err := d.People.DirectoryEntries(as, others)
	if err != nil {
		return "", err
	}
	names := make([]string, len(people))
	for i, p := range people {
		names[i] = p.DisplayName
	}
	return strings.Join(names, ", "), nil
}

// Actors implements delivery.Directory: the names the person sees in the
// directory (people.Service.DirectoryEntries), asked as them, so a guest
// names only those it shares a channel with. A disabled account keeps
// its name there for its old messages, as in Places; an erased one is
// gone. A message is titled with the account that posted it: a webhook's
// persona or a shared channel's other side is named after the posting
// account, on purpose, so a name chosen per message cannot pose as
// someone, the app or a priority.
func (d Directory) Actors(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]delivery.Actor, error) {
	as, err := d.as(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]delivery.Actor, len(ids))
	for part := range slices.Chunk(ids, people.MaxDirectoryEntries) {
		entries, err := d.People.DirectoryEntries(as, part)
		if err != nil {
			return nil, err
		}
		for _, p := range entries {
			out[p.ID] = delivery.Actor{Name: p.DisplayName, Kind: p.Kind}
		}
	}
	return out, nil
}

// WorkspaceName implements delivery.Directory.
func (d Directory) WorkspaceName(ctx context.Context) (string, error) {
	w, err := d.Workspace.Workspace(ctx)
	return w.Name, err
}

// as acts as the person, an enabled account, so they see names of what
// they may read only.
func (d Directory) as(ctx context.Context, userID uuid.UUID) (context.Context, error) {
	u, _, err := d.People.Recipient(ctx, userID)
	if err != nil {
		return nil, err
	}
	return identity.WithPrincipal(ctx, identity.Principal{UserID: userID, Role: u.Role}), nil
}
