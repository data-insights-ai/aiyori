// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package steps

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/imports"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/importing"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/mattermost"
)

// thread imports a post and its replies. Its authors must all have an
// account here, or the line is skipped whole; a reaction, a save or a
// file that cannot be imported is skipped alone, and reported. Replies to
// a post that brings nothing (no text, its files missing) stay, as posts
// of the conversation. Its followers follow it, read to its end.
func (w *worker) thread(
	ctx context.Context, channelID uuid.UUID, conversation string, root mattermost.Reply, replies []mattermost.Reply, followers []string,
) error {
	// A system post (system_join_channel and the like) is skipped: the
	// import maps none of them to chat's system messages (chat.System).
	if root.System() {
		return nil
	}
	if err := w.resolve(ctx, append(mattermost.Usernames(root, replies), followers...)); err != nil {
		return err
	}
	posts := append([]mattermost.Reply{root}, slices.DeleteFunc(slices.Clone(replies), mattermost.Reply.System)...)
	for _, p := range posts {
		if _, ok := w.people[p.User]; !ok {
			w.problem(w.unknown(p.User))
			return nil
		}
	}
	rootKey := []string{w.r.Namespace(), conversation, root.User, strconv.FormatInt(root.CreateAt, 10)}
	ids := []uuid.UUID{chat.MessageIDAt(millis(root.CreateAt), rootKey...)}
	for _, r := range posts[1:] {
		ids = append(ids, chat.MessageIDAt(millis(r.CreateAt), append(slices.Clone(rootKey), r.User, strconv.FormatInt(r.CreateAt, 10))...))
	}
	if err := w.lookupMade(ctx, ids); err != nil {
		return err
	}
	rootID, err := w.message(ctx, channelID, uuid.UUID{}, rootKey, root)
	if err != nil {
		return err
	}
	last := rootID
	for _, r := range posts[1:] {
		id, err := w.message(ctx, channelID, rootID, append(slices.Clone(rootKey), r.User, strconv.FormatInt(r.CreateAt, 10)), r)
		if err != nil {
			return err
		}
		last = cmp.Or(id, last)
	}
	if rootID == (uuid.UUID{}) {
		return nil
	}
	return w.s.p.Chats.ImportFollowers(ctx, rootID, w.known(followers), last)
}

// known are the accounts of the usernames this run brought.
func (w *worker) known(usernames []string) []uuid.UUID {
	var out []uuid.UUID
	for _, u := range usernames {
		if id, ok := w.people[u]; ok && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// message imports a post under the id of its key and returns it, zero
// when it brings nothing. A second post of the author in the same
// millisecond of the conversation, which shares that id, takes one from
// its key and its text, as Mattermost's own import tells such posts apart
// by their text.
func (w *worker) message(ctx context.Context, channelID, rootID uuid.UUID, key []string, p mattermost.Reply) (uuid.UUID, error) {
	at := millis(p.CreateAt)
	in := importing.ImportedMessage{ID: chat.MessageIDAt(at, key...), ChannelID: channelID, ThreadRootID: rootID, AuthorID: w.people[p.User],
		CreatedAt: at, Pinned: p.IsPinned, Made: w.made[chat.MessageIDAt(at, key...)]}
	if p.EditAt > p.CreateAt {
		edited := millis(p.EditAt)
		in.EditedAt = &edited
	}
	var err error
	text := p.Text()
	if in.Markdown, err = w.markdown(ctx, text); err != nil {
		return uuid.UUID{}, err
	}
	// What an earlier run stored: the message alone, its mentions as text.
	in.Earlier = slices.Compact([]string{p.Message, text})
	if in.Files, err = w.files(in.ID, p.Attachments); err != nil {
		return uuid.UUID{}, err
	}
	if in.Markdown == "" && len(in.Files) == 0 {
		if len(p.Attachments) == 0 {
			w.problem(imports.SkipInvalid)
		}
		return uuid.UUID{}, nil
	}
	in.Reactions, in.SavedBy = w.reactions(p.Reactions), w.known(p.FlaggedBy)
	in.Priority, in.Acknowledgements = w.priority(rootID, p)
	res, err := w.importMessage(ctx, in)
	if errors.Is(err, importing.ErrSameTime) {
		in.ID = chat.MessageIDAt(at, append(slices.Clone(key), text)...)
		if in.Files, err = w.files(in.ID, p.Attachments); err != nil {
			return uuid.UUID{}, err
		}
		if err := w.lookupMade(ctx, []uuid.UUID{in.ID}); err != nil {
			return uuid.UUID{}, err
		}
		in.Made = w.made[in.ID]
		res, err = w.importMessage(ctx, in)
	}
	// A reply whose root is no post of the channel, or a message under the
	// id that no import made or of another author (one erased since).
	if errors.Is(err, chat.ErrInvalidInput) || errors.Is(err, chat.ErrNotFound) || errors.Is(err, chat.ErrConflict) {
		w.problem(imports.SkipInvalid)
		return uuid.UUID{}, nil
	}
	if err != nil {
		return uuid.UUID{}, err
	}
	if res.Gone {
		w.problem(imports.SkipDeletedSince)
		return uuid.UUID{}, nil
	}
	w.count(res)
	return in.ID, w.recordMade(ctx, in.ID)
}

// lookupMade learns which of ids an import made, at one read of the
// objects.
func (w *worker) lookupMade(ctx context.Context, ids []uuid.UUID) error {
	keys := make([]string, 0, len(ids))
	for _, id := range ids {
		if !w.made[id] {
			keys = append(keys, id.String())
		}
	}
	if len(keys) == 0 {
		return nil
	}
	found, err := w.s.p.Store.Objects(ctx, w.r.Namespace(), imports.KindMessage, keys)
	for _, id := range found {
		w.made[id] = true
	}
	return err
}

// recordMade records that an import made the message, so a run again
// never brings it back once it is deleted.
func (w *worker) recordMade(ctx context.Context, id uuid.UUID) error {
	if w.made[id] {
		return nil
	}
	w.made[id] = true
	return w.put(ctx, imports.KindMessage, id.String(), id)
}

// importMessage imports a message with only the reactions and
// acknowledgements no earlier run gave it (notGiven), without its files
// when a file of the archive is damaged.
func (w *worker) importMessage(ctx context.Context, in importing.ImportedMessage) (importing.ImportResult, error) {
	given, err := w.notGiven(ctx, &in)
	if err != nil {
		return importing.ImportResult{}, err
	}
	res, err := w.s.p.Chats.ImportMessage(ctx, in)
	if mattermost.Corrupt(err) && in.Markdown != "" {
		w.problem(imports.SkipMissingFile)
		in.Files = nil
		res, err = w.s.p.Chats.ImportMessage(ctx, in)
	}
	if err != nil || res.Gone {
		return res, err
	}
	return res, w.s.p.Store.PutGiven(ctx, given)
}

// count adds what an imported message made.
func (w *worker) count(res importing.ImportResult) {
	if res.Created {
		w.counts.Messages++
	}
	w.counts.Files += res.Files
	w.counts.Reactions += res.Reactions
	w.counts.Pins += res.Pins
	w.counts.Saved += res.Saved
}

func (w *worker) reactions(in []mattermost.Reaction) []importing.ImportedReaction {
	var out []importing.ImportedReaction
	for _, r := range in {
		user, ok := w.people[r.User]
		if !ok {
			w.problem(w.unknown(r.User))
			continue
		}
		emoji, ok := w.emojiNamed(r.EmojiName)
		if !ok {
			w.problem(imports.SkipUnknownEmoji)
			continue
		}
		if !slices.ContainsFunc(out, func(x importing.ImportedReaction) bool { return x.UserID == user && x.Emoji == emoji }) {
			out = append(out, importing.ImportedReaction{UserID: user, Emoji: emoji, At: millis(max(r.CreateAt, 1))})
		}
	}
	return out
}

// files are a post's attachments that the archive holds and that fit,
// each with its type detected from its first bytes.
func (w *worker) files(messageID uuid.UUID, attachments []mattermost.Attachment) ([]importing.ImportedFile, error) {
	var out []importing.ImportedFile
	for _, a := range attachments {
		name, _ := mattermost.DataPath(a.Path) // Decode checked it
		f, ok := w.arc.File(name)
		switch {
		case !ok:
			w.problem(imports.SkipMissingFile)
			continue
		case f.UncompressedSize64 > chat.MaxImportedFileSize:
			w.problem(imports.SkipFileTooLarge)
			continue
		}
		contentType, err := w.sniff(f.Open)
		if mattermost.Corrupt(err) {
			w.problem(imports.SkipMissingFile)
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, importing.ImportedFile{
			ID: objectID(messageID.String(), name), Name: path.Base(name), ContentType: contentType,
			Size: int64(f.UncompressedSize64), Open: func() (io.ReadCloser, error) { return f.Open() },
		})
	}
	return out, nil
}

// sniff detects a file's type from its first bytes.
func (w *worker) sniff(open func() (io.ReadCloser, error)) (string, error) {
	r, err := open()
	if err != nil {
		return "", fmt.Errorf("open a file of the archive: %w", err)
	}
	defer func() { _ = r.Close() }()
	head := make([]byte, sniffSize)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", fmt.Errorf("read a file of the archive: %w", err)
	}
	return w.s.p.Detect(head[:n]), nil
}

// priority is a thread's first post's priority, as Mattermost keeps it in
// its metadata, and who acknowledged it; an unknown level is standard, a
// reply (rootID set) has none.
func (w *worker) priority(rootID uuid.UUID, p mattermost.Reply) (chat.Priority, []importing.ImportedAcknowledgement) {
	if rootID != (uuid.UUID{}) || p.Metadata == nil || p.Metadata.Priority == nil {
		return chat.Priority{}, nil
	}
	out := chat.Priority{RequestAck: p.Metadata.Priority.RequestedAck}
	if level := chat.PriorityLevel(p.Metadata.Priority.Priority); level == chat.PriorityImportant || level == chat.PriorityUrgent {
		out.Level = level
	}
	if !out.RequestAck {
		return out, nil
	}
	var acks []importing.ImportedAcknowledgement
	for _, a := range p.Acknowledgements {
		user, ok := w.people[a.User]
		if !ok {
			w.problem(w.unknown(a.User))
			continue
		}
		if !slices.ContainsFunc(acks, func(x importing.ImportedAcknowledgement) bool { return x.UserID == user }) {
			acks = append(acks, importing.ImportedAcknowledgement{UserID: user, At: millis(max(a.AcknowledgedAt, 1))})
		}
	}
	return out, acks
}
