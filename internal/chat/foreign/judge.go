// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package foreign

import (
	"context"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Chat is what Judge needs of conversations, for the caller in the context.
type Chat interface {
	CanPost(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) error
	// MessagesByID reads the messages of a run's material, at most
	// chat.MaxMessagesByID at once, to see who wrote them.
	MessagesByID(ctx context.Context, ids []uuid.UUID) ([]chat.MessageView, []uuid.UUID, error)
}

// Accounts tells who an account is.
type Accounts interface {
	// PrincipalOf rebuilds a person as they sign in now.
	PrincipalOf(ctx context.Context, userID, keyID uuid.UUID) (identity.Principal, error)
	Kinds(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error)
}

// Judge says whose texts a channel trusts.
type Judge struct {
	Chat     Chat
	Accounts Accounts
}

// Claimed is material another process says a run read, of which this one
// believes no author and no kind it does not know: what vouches for a value
// Resolved reads again.
func Claimed(material []Material) []Material {
	out := make([]Material, 0, len(material))
	for _, m := range material {
		switch m.Origin.Kind {
		case OriginMessage, OriginTrigger, OriginToolResult, OriginFile, OriginInstruction:
			m.Author = uuid.UUID{}
			out = append(out, m)
		}
	}
	return out
}

// Resolved is material with each message read again as the caller: its
// current text, and its author only when a person wrote it here, never a
// relayed copy, an integration's persona, an assistant, a service account
// or a workflow that posted as them. Of a quote only the comment is
// theirs: the quoted words come as a text of their own, without author,
// behind the others. A message the caller cannot read carries nothing.
//
// Each origin keeps only what every reader of the channel may see, since
// the proposal names it to them, in exports and to assistants: a message of
// the channel its id, anything else its kind alone. A run reads beyond
// the channel (another channel's message or file through the asker's
// access, a private connector's result, a workflow's step), and its id or
// name would tell the channel's readers of something they cannot open.
func (j Judge) Resolved(ctx context.Context, channelID uuid.UUID, material []Material) ([]Material, error) {
	out := slices.Clone(material)
	at := map[uuid.UUID][]int{}
	var ids []uuid.UUID
	for i, m := range out {
		out[i].Origin = Origin{Kind: m.Origin.Kind}
		if m.Origin.Kind != OriginMessage {
			continue
		}
		out[i].Text, out[i].Author = "", uuid.UUID{}
		id, err := uuid.Parse(m.Origin.ID)
		if err != nil {
			continue
		}
		if _, seen := at[id]; !seen {
			ids = append(ids, id)
		}
		at[id] = append(at[id], i)
	}
	for chunk := range slices.Chunk(ids, chat.MaxMessagesByID) {
		views, _, err := j.Chat.MessagesByID(ctx, chunk)
		if err != nil {
			return nil, err
		}
		for _, v := range views {
			read := readAgain(v, channelID)
			if quoted, comment, quotes := quotedIn(v); quotes {
				out = append(out, Material{Origin: read.Origin, Text: quoted})
				read.Text = comment
			}
			for _, i := range at[v.ID] {
				out[i] = read
			}
		}
	}
	return out, nil
}

// readAgain is a message of a run's material as Resolved reads it.
func readAgain(v chat.MessageView, channelID uuid.UUID) Material {
	m := Material{Origin: Origin{Kind: OriginMessage}, Text: v.Markdown}
	if v.ChannelID == channelID {
		m.Origin.ID = v.ID.String()
	}
	if v.AuthorKind == identity.KindPerson && !v.Relayed() && v.Persona == nil && v.Automation == nil && !v.Deleted() {
		m.Author = v.AuthorID
	}
	return m
}

// quotedIn parts a quote's text into the quoted words and its author's
// comment: the words end at the first blank line, which chat never puts
// inside them and no edit moves (messages.quoteText).
func quotedIn(v chat.MessageView) (quoted, comment string, ok bool) {
	if v.Quote.AuthorID == (uuid.UUID{}) {
		return "", "", false
	}
	quoted, comment, _ = strings.Cut(v.Markdown, "\n\n")
	return quoted, comment, true
}

// Posters says whether a text's author is a person who may post in the
// channel now, each author asked once: what they wrote is no foreign
// input.
func (j Judge) Posters(ctx context.Context, channelID uuid.UUID) func(Material) bool {
	known := map[uuid.UUID]bool{}
	return func(m Material) bool {
		if m.Author == (uuid.UUID{}) {
			return false
		}
		if may, ok := known[m.Author]; ok {
			return may
		}
		may := j.MayPost(ctx, m.Author, channelID)
		known[m.Author] = may
		return may
	}
}

// MayPost reports whether the account is a person who may post in the
// channel as they sign in now; nobody, and any failure, counts as no.
func (j Judge) MayPost(ctx context.Context, userID, channelID uuid.UUID) bool {
	if userID == (uuid.UUID{}) {
		return false
	}
	kinds, err := j.Accounts.Kinds(ctx, []uuid.UUID{userID})
	if err != nil || kinds[userID] != identity.KindPerson {
		return false
	}
	p, err := j.Accounts.PrincipalOf(ctx, userID, uuid.UUID{})
	if err != nil {
		return false
	}
	return j.Chat.CanPost(identity.WithPrincipal(ctx, p), channelID, chat.NewMessage{}) == nil
}
