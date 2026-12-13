// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package importing

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
)

// What an import from another chat system (internal/modules/imports) writes. The
// methods check no caller: the imports module allows only admins and
// gives each object an id derived from its key in the source, so an
// import that runs again finds what it made and makes nothing twice.
// Imported history notifies nobody, mentions nobody and moves nothing
// unread; FinishImport sets the members' read positions at its end.

// ImportedChannel is a public or private channel from an import.
type ImportedChannel struct {
	ID          uuid.UUID
	Name        string
	Private     bool
	Topic       string
	Description string
	CreatedBy   uuid.UUID
	CreatedAt   time.Time
	ArchivedAt  *time.Time
}

// ImportedMember is a member an import adds.
type ImportedMember struct {
	UserID uuid.UUID
	Owner  bool
}

// ImportedFile is an attachment of an imported message. ContentType is
// detected from its bytes by the importer; Open reads them.
type ImportedFile struct {
	ID          uuid.UUID
	Name        string
	ContentType string
	Size        int64
	Open        func() (io.ReadCloser, error)
}

// ImportedReaction is one person's emoji on an imported message.
type ImportedReaction struct {
	UserID uuid.UUID
	Emoji  string
	At     time.Time
}

// ImportedAcknowledgement is one person's acknowledgement of an imported
// message that asks for it.
type ImportedAcknowledgement struct {
	UserID uuid.UUID
	At     time.Time
}

// ImportedMessage is a message or reply from an import, with its last
// text (the source keeps no earlier versions), files, reactions, pin, who
// saved it, and a thread's first message's priority with who acknowledged
// it. Markdown has the source's mentions as tokens; Earlier are
// the texts an earlier import may have stored for it (the source's text
// before mentions and message attachments were brought over), which an
// import again replaces with Markdown.
type ImportedMessage struct {
	ID           uuid.UUID
	ChannelID    uuid.UUID
	ThreadRootID uuid.UUID
	AuthorID     uuid.UUID
	CreatedAt    time.Time
	EditedAt     *time.Time
	Markdown     string
	Earlier      []string
	Files        []ImportedFile
	// Cards are the structured blocks under the text, checked as
	// rich.CheckCards; the caller that imports sets them. The Mattermost
	// import (internal/modules/imports) sets none: it writes a post's
	// props.attachments into its text (mattermost.Reply.Text).
	Cards     []rich.Card
	Reactions []ImportedReaction
	Pinned    bool
	SavedBy   []uuid.UUID
	Priority  chat.Priority
	// Acknowledgements count only for a message that asks for them.
	Acknowledgements []ImportedAcknowledgement
	// Made says an earlier import made the message: gone now, it was
	// deleted since and stays gone.
	Made bool
}

// ImportResult says what ImportMessage made: the message, or for one
// imported before what it lacked; all zero when it had everything.
type ImportResult struct {
	Created                       bool
	Files, Reactions, Pins, Saved int
	// Gone is a message an earlier import made that was deleted since.
	Gone bool
}

// maxImportedNameTries is how many suffixes an imported channel's name
// gets before it is refused: "general", "general-2" and so on.
const maxImportedNameTries = 20

// ImportChannel creates an imported channel unless one with its id
// exists, under its name or, when that is taken, the name with a number;
// false when it existed.
func (s *Service) ImportChannel(ctx context.Context, in ImportedChannel) (bool, error) {
	if _, err := s.store.ChannelByID(ctx, in.ID); err == nil {
		return false, nil
	} else if !errors.Is(err, chat.ErrNotFound) {
		return false, err
	}
	topic := truncateRunes(strings.TrimSpace(in.Topic), 250)
	description := truncateRunes(strings.TrimSpace(in.Description), chat.MaxDescription)
	c := chat.Channel{ID: in.ID, Kind: chat.KindPublic, Topic: topic, Description: description, CreatedBy: in.CreatedBy, CreatedAt: in.CreatedAt,
		ArchivedAt: in.ArchivedAt, AssistantMode: chat.AssistantMention, Posting: chat.DefaultPosting(), LinkPreviews: true}
	if in.Private {
		c.Kind = chat.KindPrivate
	}
	base := importedName(in.Name)
	for try := 1; try <= maxImportedNameTries; try++ {
		c.Name = base
		if try > 1 {
			c.Name = fmt.Sprintf("%s-%d", truncateRunes(base, 76), try)
		}
		err := chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
			if err := tx.InsertChannel(ctx, c); err != nil {
				return err
			}
			if c.Kind == chat.KindPublic {
				events.Add(chat.Event{Type: chat.ChannelsChanged, Topic: chat.PublicChannels, ChannelID: c.ID})
			}
			return tx.UpdateChannel(ctx, c)
		})
		if err == nil || !errors.Is(err, chat.ErrConflict) {
			return err == nil, err
		}
		if _, err := s.store.ChannelByID(ctx, in.ID); err == nil {
			return false, nil // made meanwhile under this id
		}
	}
	return false, fmt.Errorf("%w: name: taken by another channel", chat.ErrConflict)
}

var notInName = regexp.MustCompile(`[^a-z0-9_-]+`)

// importedName is a channel name of another system made valid here.
func importedName(raw string) string {
	name := strings.Trim(notInName.ReplaceAllString(strings.ToLower(raw), "-"), "-_")
	if name == "" {
		name = "imported"
	}
	return truncateRunes(name, 80)
}

func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// ImportDirect returns the direct conversation of people (1 to 8), made
// by the import when they have none; true when it made it.
func (s *Service) ImportDirect(ctx context.Context, people []uuid.UUID, createdBy uuid.UUID, at time.Time) (uuid.UUID, bool, error) {
	people, key := chat.DirectKey(people)
	if len(people) == 0 || len(people) > 8 {
		return uuid.UUID{}, false, fmt.Errorf("%w: 1 to 8 people", chat.ErrInvalidInput)
	}
	if c, err := s.store.ChannelByDirectKey(ctx, key); err == nil {
		return c.ID, false, nil
	} else if !errors.Is(err, chat.ErrNotFound) {
		return uuid.UUID{}, false, err
	}
	c := chat.NewDirect(key, createdBy, at)
	err := chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		if err := tx.InsertChannel(ctx, c); err != nil {
			return err
		}
		for _, id := range people {
			m := chat.Member{ChannelID: c.ID, UserID: id, Role: chat.RoleMember, JoinedAt: at}
			if err := tx.InsertMember(ctx, m); err != nil {
				return err
			}
			events.ToMembers([]chat.Member{m})
		}
		return nil
	})
	if errors.Is(err, chat.ErrConflict) {
		existing, err := s.store.ChannelByDirectKey(ctx, key)
		return existing.ID, false, err
	}
	return c.ID, err == nil, err
}

// ImportMembers adds the members not in the channel yet and returns how
// many it added; each hears that their conversations changed.
func (s *Service) ImportMembers(ctx context.Context, channelID uuid.UUID, members []ImportedMember, at time.Time) (int, error) {
	added := 0
	err := chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		for _, in := range members {
			m := chat.Member{ChannelID: channelID, UserID: in.UserID, Role: chat.RoleMember, JoinedAt: at}
			if in.Owner {
				m.Role = chat.RoleOwner
			}
			ok, err := tx.InsertNewMember(ctx, m)
			if err != nil {
				return err
			}
			if ok {
				added++
				events.ToMembers([]chat.Member{m})
			}
		}
		return nil
	})
	return added, err
}
