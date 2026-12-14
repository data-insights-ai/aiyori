// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package importing

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
	"github.com/data-insights-ai/aiyori/internal/chat/organizing"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
)

// ErrSameTime is a second post of an author in one millisecond of a
// conversation, which shares the first's id and has another text: the
// importer gives it an id of its own, never merges it into the first.
var ErrSameTime = fmt.Errorf("%w: another post of this author and time was imported", chat.ErrConflict)

// ImportMessage stores an imported message with its files, reactions,
// pin, saves, mentions, priority, acknowledgements and cards. A message whose
// id exists is completed instead (complete), so an import that runs again adds what an earlier
// one could not bring and makes nothing twice; one an earlier import
// made (in.Made) that is gone was deleted since (retention, a person)
// and stays gone (Gone). Its files are stored first, under their own
// ids, so a run that stopped in between stores each once; the message
// and the rest commit together.
func (s *Service) ImportMessage(ctx context.Context, in ImportedMessage) (ImportResult, error) {
	m, err := s.store.MessageByID(ctx, in.ID)
	switch {
	case err == nil:
		return s.complete(ctx, m, in)
	case !errors.Is(err, chat.ErrNotFound):
		return ImportResult{}, err
	case in.Made:
		return ImportResult{Gone: true}, nil
	}
	cards, err := rich.CheckCards(in.Cards)
	if err != nil {
		return ImportResult{}, err
	}
	if in.Markdown == "" && len(in.Files) == 0 && len(cards) == 0 {
		return ImportResult{}, fmt.Errorf("%w: a message needs text, files or cards", chat.ErrInvalidInput)
	}
	for _, f := range in.Files {
		if err := s.importFile(ctx, in, f); err != nil {
			return ImportResult{}, err
		}
	}
	m = chat.Message{ID: in.ID, ChannelID: in.ChannelID, ThreadRootID: in.ThreadRootID, AuthorID: in.AuthorID, CreatedAt: in.CreatedAt,
		EditedAt: in.EditedAt, Imported: true, Priority: in.Priority, Cards: cards}
	res := ImportResult{Created: true, Files: len(in.Files)}
	err = chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, _ *chat.Events) error {
		if err := insertImported(ctx, tx, m, in); err != nil {
			return err
		}
		if err := importMentions(ctx, tx, m, in.Markdown); err != nil {
			return err
		}
		return importExtras(ctx, tx, m, in, &res)
	})
	if errors.Is(err, chat.ErrConflict) { // imported meanwhile under this id
		return ImportResult{}, nil
	}
	return res, err
}

// stored is how a message imported before stands to the text an import
// brings again.
type stored int

const (
	storedSame    stored = iota // the text, or one edited at the source since: the first imported stays
	storedEarlier               // the text before mentions and message attachments were brought over
	storedEdited                // edited here since: left as it is
)

// complete adds to a message imported before what it lacks: the files
// that were missing, reactions, acknowledgements (of a message that asks
// for them), pin and saves, and the mentions of a text stored before the import brought them over, which it rewrites in
// place (version 1: no edit mark, and nobody is told). Each is keyed, so
// nothing is added twice. Only a message an import made, in the same
// conversation and by the same author, is completed (else ErrConflict);
// one deleted or edited here since is left as it is.
func (s *Service) complete(ctx context.Context, m chat.Message, in ImportedMessage) (ImportResult, error) {
	if !m.Imported || m.ChannelID != in.ChannelID || m.AuthorID != in.AuthorID {
		return ImportResult{}, fmt.Errorf("%w: a message no import made, or of another conversation or author, has the id", chat.ErrConflict)
	}
	if m.Deleted() {
		return ImportResult{}, nil
	}
	st, err := s.storedAs(ctx, in)
	if err != nil || st == storedEdited {
		return ImportResult{}, err
	}
	for _, f := range in.Files {
		if err := s.importFile(ctx, in, f); err != nil {
			return ImportResult{}, err
		}
	}
	var res ImportResult
	err = chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, _ *chat.Events) error {
		// A post of files alone has no text now, but an earlier run may
		// have stored its blank text: that stays rather than becoming an
		// empty version.
		if st == storedEarlier && in.Markdown != "" {
			if err := tx.PutFirstVersion(ctx, chat.Version{MessageID: m.ID, Number: 1, Markdown: in.Markdown, CreatedAt: m.CreatedAt}); err != nil {
				return err
			}
		}
		if err := importMentions(ctx, tx, m, in.Markdown); err != nil {
			return err
		}
		if res.Files, err = attachNew(ctx, tx, m, in.Files); err != nil {
			return err
		}
		return importExtras(ctx, tx, m, in, &res)
	})
	return res, err
}

// storedAs is how the message of in.ID stands to in. Two posts of one
// author in one millisecond of a conversation share an id, and the second
// is ErrSameTime. A post edited at the source since keeps the text first
// imported; one a person edited here keeps theirs.
func (s *Service) storedAs(ctx context.Context, in ImportedMessage) (stored, error) {
	versions, err := s.store.VersionsOfMessage(ctx, in.ID)
	if err != nil {
		return 0, err
	}
	first := ""
	for _, v := range versions {
		if v.Number == 1 {
			first = v.Markdown
		}
	}
	switch {
	case len(versions) > 1:
		return storedEdited, nil
	case first == in.Markdown:
		return storedSame, nil
	case slices.Contains(in.Earlier, first):
		return storedEarlier, nil
	case in.EditedAt != nil:
		return storedSame, nil
	}
	return 0, ErrSameTime
}

// insertImported stores an imported message, under a root of its channel,
// with its text and files.
func insertImported(ctx context.Context, tx Store, m chat.Message, in ImportedMessage) error {
	if m.Reply() {
		root, err := tx.MessageByID(ctx, m.ThreadRootID)
		if err := chat.RootOf(root, err, m.ChannelID); err != nil {
			return err
		}
	}
	if err := tx.InsertMessage(ctx, m); err != nil {
		return err
	}
	if in.Markdown != "" {
		if err := tx.InsertVersion(ctx, chat.Version{MessageID: m.ID, Number: 1, Markdown: in.Markdown, CreatedAt: m.CreatedAt}); err != nil {
			return err
		}
	}
	for _, f := range in.Files {
		if err := tx.AttachToMessage(ctx, f.ID, m.ID); err != nil {
			return err
		}
	}
	return nil
}

// attachNew attaches the files that are not attached yet and counts
// them.
func attachNew(ctx context.Context, tx Store, m chat.Message, fs []ImportedFile) (int, error) {
	n := 0
	for _, f := range fs {
		att, err := tx.AttachmentByID(ctx, f.ID)
		if err != nil {
			return n, err
		}
		if att.MessageID != (uuid.UUID{}) {
			continue
		}
		if err := tx.AttachToMessage(ctx, f.ID, m.ID); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// importMentions records whom an imported text mentions, members of its
// channel other than its author, and its broadcast, as history: nobody
// is told, and the read positions FinishImport sets leave them read.
// Recorded mentions stay, so a run again adds none twice.
func importMentions(ctx context.Context, tx Store, m chat.Message, markdown string) error {
	set := mentions.Parse(markdown)
	if len(set.People) == 0 && set.Broadcast == "" {
		return nil
	}
	if set.Broadcast != "" {
		if err := tx.SetBroadcast(ctx, m, set.Broadcast); err != nil {
			return err
		}
	}
	members, err := tx.MembersOfChannel(ctx, m.ChannelID)
	if err != nil {
		return err
	}
	people := slices.DeleteFunc(set.People, func(id uuid.UUID) bool {
		return id == m.AuthorID || !slices.ContainsFunc(members, func(mb chat.Member) bool { return mb.UserID == id })
	})
	if len(people) == 0 {
		return nil
	}
	return tx.InsertMentions(ctx, m, people[:min(len(people), mentions.MaxMentions)])
}

// importExtras stores an imported message's reactions, acknowledgements,
// pin and saves.
func importExtras(ctx context.Context, tx Store, m chat.Message, in ImportedMessage, res *ImportResult) error {
	if err := importAcknowledgements(ctx, tx, m, in.Acknowledgements); err != nil {
		return err
	}
	for _, r := range in.Reactions {
		added, err := tx.InsertReaction(ctx, chat.Reaction{MessageID: m.ID, Emoji: r.Emoji, UserID: r.UserID, CreatedAt: r.At})
		if err != nil {
			return err
		}
		if added {
			res.Reactions++
		}
	}
	if in.Pinned {
		pinned, err := importPin(ctx, tx, m)
		if err != nil {
			return err
		}
		if pinned {
			res.Pins++
		}
	}
	for _, id := range in.SavedBy {
		added, err := tx.InsertSaved(ctx, organizing.Saved{ID: uuid.NewV7(), UserID: id, Message: m, SavedAt: m.CreatedAt})
		if err != nil {
			return err
		}
		if added {
			res.Saved++
		}
	}
	return nil
}

// importPin pins an imported message while its channel has room; one
// beyond MaxPins stays unpinned.
func importPin(ctx context.Context, tx Store, m chat.Message) (bool, error) {
	n, err := tx.CountPins(ctx, m.ChannelID)
	if err != nil || n >= organizing.MaxPins {
		return false, err
	}
	return tx.InsertPin(ctx, organizing.Pin{Message: m, PinnedBy: m.AuthorID, PinnedAt: m.CreatedAt})
}

// importFile stores one file of an imported message, unless it is stored.
func (s *Service) importFile(ctx context.Context, in ImportedMessage, f ImportedFile) error {
	if att, err := s.store.AttachmentByID(ctx, f.ID); err == nil && att.State == chat.AttachmentReady {
		return nil
	} else if err != nil && !errors.Is(err, chat.ErrNotFound) {
		return err
	}
	if f.Size > chat.MaxImportedFileSize {
		return chat.ErrTooLarge
	}
	name, err := chat.NormalizeFileName(f.Name)
	if err != nil {
		name = "file"
	}
	att := chat.Attachment{ID: f.ID, ChannelID: in.ChannelID, UploaderID: in.AuthorID, Name: name, ContentType: chat.NormalizeContentType(f.ContentType),
		State: chat.AttachmentScanning, CreatedAt: in.CreatedAt}
	if err := s.store.InsertAttachment(ctx, att); err != nil && !errors.Is(err, chat.ErrConflict) {
		return err
	}
	body, err := f.Open()
	if err != nil {
		return fmt.Errorf("open the file: %w", err)
	}
	defer func() { _ = body.Close() }()
	limited := files.LimitSize(body, chat.MaxImportedFileSize)
	if err := s.k.Blobs().Put(ctx, att.BlobKey(), limited, storage.ObjectMeta{ContentType: att.ContentType}); err != nil {
		return fmt.Errorf("store the file: %w", err)
	}
	// An imported file is ready at once: the import keeps what the source
	// held, which its people had already shared there.
	return s.store.MarkAttachmentReady(ctx, att.ID, limited.Count(), chat.AttachmentReady, chat.ScanNone, s.k.Now())
}

// importAcknowledgements stores who acknowledged a message that asks for
// it; the rest are dropped, as the source should have none. Each is
// keyed, so a run again adds none twice.
func importAcknowledgements(ctx context.Context, tx Store, m chat.Message, acks []ImportedAcknowledgement) error {
	if !m.Priority.RequestAck {
		return nil
	}
	for _, a := range acks {
		if _, err := tx.InsertAcknowledgement(ctx, chat.Acknowledgement{MessageID: m.ID, UserID: a.UserID, At: a.At}); err != nil {
			return err
		}
	}
	return nil
}
