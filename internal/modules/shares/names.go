// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package shares

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/mentions"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
)

// maxNamed is how many people a relayed text's mentions are named for;
// the directory answers that many at once.
const maxNamed = people.MaxDirectoryEntries

// nameBook holds the names a relayed message needs: its author's and
// those its mentions name.
type nameBook struct {
	people map[uuid.UUID]string
	groups map[uuid.UUID]string
}

// names looks up the author and the people and groups markdown mentions,
// as the share's account in ctx sees them in the directory.
func (s *Service) names(ctx context.Context, markdown string, author uuid.UUID) (nameBook, error) {
	book := nameBook{people: map[uuid.UUID]string{}, groups: map[uuid.UUID]string{}}
	mentioned, groups := mentions.IDs(markdown)
	people := []uuid.UUID{author}
	for _, id := range mentioned {
		if id != author && len(people) < maxNamed {
			people = append(people, id)
		}
	}
	entries, err := s.p.People.DirectoryEntries(ctx, people)
	if err != nil {
		return nameBook{}, err
	}
	for _, e := range entries {
		book.people[e.ID] = e.DisplayName
	}
	if len(groups) > 0 {
		if book.groups, err = s.p.Groups.GroupNames(ctx, groups); err != nil {
			return nameBook{}, err
		}
	}
	return book, nil
}

// person is an account's name; "" for one the directory does not name.
func (b nameBook) person(id uuid.UUID) string { return b.people[id] }

// token writes a mention as plain text: "@" and the name.
func (b nameBook) token(token string) string {
	switch token {
	case "channel", "here":
		return "@" + token
	}
	if g, ok := strings.CutPrefix(token, "group:"); ok {
		if id, err := uuid.Parse(g); err == nil && b.groups[id] != "" {
			return "@" + b.groups[id]
		}
		return "@group"
	}
	if id, err := uuid.Parse(token); err == nil && b.people[id] != "" {
		return "@" + b.people[id]
	}
	return "@someone"
}

// plainName is an author's name from the other side as this side keeps
// it: no control characters, trimmed, at most 80 characters.
func plainName(raw string) string {
	name := strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(raw, "")))
	if utf8.RuneCountInString(name) > 80 {
		name = string([]rune(name)[:80])
	}
	return name
}

// recordPeerShare notes what the other side did to a share; no caller
// here acted.
func (s *Service) recordPeerShare(ctx context.Context, sh Share, what string) {
	if s.p.Audit == nil {
		return
	}
	action := audit.ChannelShareConnected
	if what == "ended" {
		action = audit.ChannelShareEnded
	}
	s.p.Audit.Record(ctx, audit.Entry{Action: action, Target: "channel-shares/" + sh.ID.String(),
		Details: map[string]string{"channelId": sh.ChannelID.String(), "peerShareId": sh.PeerShareID.String(), "by": "peer"}})
}
