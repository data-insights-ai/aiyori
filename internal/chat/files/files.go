// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package files

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// FileKind groups files by the type detected from their content, for a
// channel's file list: the API's ChannelFileKind.
type FileKind string

// The kinds; documents are PDFs and text. The empty kind is every file.
const (
	FileImage    FileKind = "image"
	FileVideo    FileKind = "video"
	FileAudio    FileKind = "audio"
	FileDocument FileKind = "document"
	FileOther    FileKind = "other"
)

// FileSort is an order of a channel's files.
type FileSort string

// The orders of a channel's files: newest first, by name (a to z), largest
// first.
const (
	SortNewest FileSort = "newest"
	SortByName FileSort = "name"
	SortBySize FileSort = "size"
)

// maxFileText is the longest text the files are searched for by name.
const maxFileText = 100

// FileQuery asks for a page of a channel's files: of Kind (every kind when
// empty), whose name contains Text, in Sort's order, after Cursor (the
// Next of the page before; empty for the first).
type FileQuery struct {
	Kind   FileKind
	Text   string
	Sort   FileSort
	Cursor string
	Limit  int
}

// FileKey is a file's place in an order: what a cursor carries. Only the
// parts of the order are used: the id (newest first), the name and the
// id, or the size and the id.
type FileKey struct {
	Name string
	Size int64
	ID   uuid.UUID
}

// FileListing is a FileQuery as the store answers it, behind After when
// it is not nil.
type FileListing struct {
	Kind  FileKind
	Text  string
	Sort  FileSort
	After *FileKey
	Limit int
}

// FilePage is one page of a channel's files and the cursor of the next,
// empty after the last.
type FilePage struct {
	Items []chat.Attachment
	Next  string
}

// Files lists the files attached to a channel's messages that are not
// deleted, searched by name, of one kind, sorted, a page at a time:
// whoever reads the channel may, as they download them. An agent that is
// no member gets the files of messages its grant reads, in full pages,
// and its cursor comes from the last of those: one made from a file it
// does not read would carry that file's name, size and id.
func (s *Service) Files(ctx context.Context, channelID uuid.UUID, q FileQuery) (FilePage, error) {
	a, err := s.k.ReadAccess(ctx, channelID)
	if err != nil {
		return FilePage{}, err
	}
	l, err := fileListing(q)
	if err != nil {
		return FilePage{}, err
	}
	limit := paging.Limit(q.Limit)
	l.Limit = limit + 1
	var kept []chat.Attachment
	for {
		files, err := s.store.FilesOfChannel(ctx, channelID, l)
		if err != nil {
			return FilePage{}, err
		}
		got := len(files)
		if got > 0 {
			last := files[got-1]
			l.After = &FileKey{Name: last.Name, Size: last.Size, ID: last.ID}
		}
		if !a.CanRead() {
			if files, err = s.readable(ctx, a, files); err != nil {
				return FilePage{}, err
			}
		}
		kept = append(kept, files...)
		// Done with a page and one more to tell there is a next, or when
		// the store has no more.
		if len(kept) > limit || got < l.Limit {
			break
		}
	}
	if len(kept) <= limit {
		return FilePage{Items: kept}, nil
	}
	last := kept[limit-1]
	next := chat.EncodeKey(string(l.Sort)+"/"+string(l.Kind), last.Name, strconv.FormatInt(last.Size, 10), last.ID.String())
	return FilePage{Items: kept[:limit], Next: next}, nil
}

// readable keeps of files those whose message the caller reads
// (Access.Reads).
func (s *Service) readable(ctx context.Context, a chat.Access, files []chat.Attachment) ([]chat.Attachment, error) {
	ids := make([]uuid.UUID, len(files))
	for i, f := range files {
		ids[i] = f.MessageID
	}
	messages, err := s.store.MessagesByID(ctx, ids)
	if err != nil {
		return nil, err
	}
	reads := make(map[uuid.UUID]bool, len(messages))
	for _, m := range messages {
		reads[m.ID] = a.Reads(m)
	}
	return slices.DeleteFunc(files, func(f chat.Attachment) bool { return !reads[f.MessageID] }), nil
}

// fileListing checks a query and reads its cursor, which must have been
// made for the same order and kind.
func fileListing(q FileQuery) (FileListing, error) {
	l := FileListing{Kind: q.Kind, Text: strings.TrimSpace(q.Text), Sort: cmp.Or(q.Sort, SortNewest)}
	if !slices.Contains([]FileKind{"", FileImage, FileVideo, FileAudio, FileDocument, FileOther}, l.Kind) {
		return l, fmt.Errorf("%w: type: image, video, audio, document or other", chat.ErrInvalidInput)
	}
	if !slices.Contains([]FileSort{SortNewest, SortByName, SortBySize}, l.Sort) {
		return l, fmt.Errorf("%w: sort: one of newest, name, size", chat.ErrInvalidInput)
	}
	if utf8.RuneCountInString(l.Text) > maxFileText || !chat.PlainText(l.Text) {
		return l, fmt.Errorf("%w: q: at most %d characters", chat.ErrInvalidInput, maxFileText)
	}
	if q.Cursor == "" {
		return l, nil
	}
	parts, err := chat.DecodeKey(q.Cursor, 4)
	if err != nil {
		return l, err
	}
	size, sErr := strconv.ParseInt(parts[2], 10, 64)
	id, idErr := uuid.Parse(parts[3])
	if parts[0] != string(l.Sort)+"/"+string(l.Kind) || sErr != nil || size < 0 || idErr != nil {
		return l, paging.InvalidCursor(chat.ErrInvalidInput)
	}
	l.After = &FileKey{Name: parts[1], Size: size, ID: id}
	return l, nil
}
