// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles"
)

// workspacesCases are what a workfiles.Store holds of the conversations'
// workspaces and their files, none under a legal hold.
var workspacesCases = cases{
	{"a conversation's workspace is made once and its files changed", changedWorkspaces},
	{"an unused workspace expires with its files, a used one stays", expiredWorkspaces},
	{"a person's files are listed, erased and expire", writtenFiles},
}

// stored is the file at path of blob, written for ada at minute.
func stored(path, blob string, ada uuid.UUID, minute int) workfiles.Stored {
	return workfiles.Stored{Path: path, Size: int64(len(blob)), UpdatedAt: at(minute), Blob: blob, WrittenBy: ada}
}

// put writes files into workspace.
func put(t *testing.T, s Stores, workspace uuid.UUID, files ...workfiles.Stored) workfiles.Change {
	t.Helper()
	return must(s.Workspaces.Change(t.Context(), workspace, func([]workfiles.Stored) (workfiles.Change, error) {
		return workfiles.Change{Put: files}, nil
	}))(t)
}

func paths(files []workfiles.Stored) []string {
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = f.Path
	}
	return out
}

func changedWorkspaces(t *testing.T, s Stores) {
	ctx, ada, conversation := t.Context(), uuid.NewV7(), workfiles.Conversation{ChannelID: uuid.NewV7()}
	id := must(s.Workspaces.Open(ctx, conversation, at(1)))(t)
	if again := must(s.Workspaces.Open(ctx, conversation, at(2)))(t); again != id {
		t.Errorf("opened again: %v, want %v", again, id)
	}
	thread := conversation
	thread.ThreadRootID = uuid.NewV7()
	if other := must(s.Workspaces.Open(ctx, thread, at(2)))(t); other == id {
		t.Error("a thread shares its channel's workspace")
	}
	put(t, s, id, stored("notes.md", "blob-1", ada, 3), stored("data/a.csv", "blob-2", ada, 3))
	if got := paths(must(s.Workspaces.Files(ctx, id))(t)); !slices.Equal(got, []string{"data/a.csv", "notes.md"}) {
		t.Errorf("by path: %v", got)
	}
	var seen []string
	ch := must(s.Workspaces.Change(ctx, id, func(current []workfiles.Stored) (workfiles.Change, error) {
		seen = paths(current)
		return workfiles.Change{Put: []workfiles.Stored{stored("notes.md", "blob-3", ada, 4)}, Remove: []string{"data/a.csv"}}, nil
	}))(t)
	if !slices.Equal(seen, []string{"data/a.csv", "notes.md"}) {
		t.Errorf("decided on: %v", seen)
	}
	if replaced := slices.Sorted(slices.Values(ch.Replaced)); !slices.Equal(replaced, []string{"blob-1", "blob-2"}) {
		t.Errorf("the blobs replaced: %v", ch.Replaced)
	}
	got := must(s.Workspaces.File(ctx, id, "notes.md"))(t)
	if got.Blob != "blob-3" || got.Size != 6 || !got.UpdatedAt.Equal(at(4)) || got.WrittenBy != ada {
		t.Errorf("the new version: %+v", got)
	}
	if _, err := s.Workspaces.File(ctx, id, "data/a.csv"); !errors.Is(err, workfiles.ErrNoFile) {
		t.Errorf("a removed file: %v", err)
	}
	refused := errors.New("too big")
	_, err := s.Workspaces.Change(ctx, id, func([]workfiles.Stored) (workfiles.Change, error) { return workfiles.Change{}, refused })
	if !errors.Is(err, refused) {
		t.Errorf("a change decided against: %v", err)
	}
	if got := slices.Sorted(slices.Values(must(s.Workspaces.Named(ctx, []string{"blob-1", "blob-3", "blob-9"}))(t))); !slices.Equal(got, []string{"blob-3"}) {
		t.Errorf("the blobs a file names: %v", got)
	}
}

func expiredWorkspaces(t *testing.T, s Stores) {
	ctx, ada := t.Context(), uuid.NewV7()
	late := must(s.Workspaces.Open(ctx, workfiles.Conversation{ChannelID: uuid.NewV7()}, at(3)))(t)
	early := must(s.Workspaces.Open(ctx, workfiles.Conversation{ChannelID: uuid.NewV7()}, at(1)))(t)
	used := must(s.Workspaces.Open(ctx, workfiles.Conversation{ChannelID: uuid.NewV7()}, at(20)))(t)
	put(t, s, early, stored("a.txt", "blob-a", ada, 1), stored("b.txt", "blob-b", ada, 1))
	if got := must(s.Workspaces.Expired(ctx, at(10)))(t); !equalIDs(got, early, late) {
		t.Errorf("unused since minute 10, the longest first: %v", got)
	}
	blobs, deleted := must2(s.Workspaces.Expire(ctx, early, at(10)))(t)
	if !deleted || !slices.Equal(slices.Sorted(slices.Values(blobs)), []string{"blob-a", "blob-b"}) {
		t.Errorf("expired: %v, %v", blobs, deleted)
	}
	if got := must(s.Workspaces.Files(ctx, early))(t); len(got) != 0 {
		t.Errorf("its files: %v", paths(got))
	}
	if _, deleted := must2(s.Workspaces.Expire(ctx, used, at(10)))(t); deleted {
		t.Error("a workspace used since")
	}
	if n := must(s.Workspaces.ReleaseKept(ctx))(t); n != 0 {
		t.Errorf("nothing held, nothing released: %d", n)
	}
}

func writtenFiles(t *testing.T, s Stores) {
	ctx, ada, bob := t.Context(), uuid.NewV7(), uuid.NewV7()
	conversation := workfiles.Conversation{ChannelID: uuid.NewV7(), ThreadRootID: uuid.NewV7()}
	id := must(s.Workspaces.Open(ctx, conversation, at(1)))(t)
	other := must(s.Workspaces.Open(ctx, workfiles.Conversation{ChannelID: uuid.NewV7()}, at(1)))(t)
	put(t, s, id, stored("late.md", "blob-1", ada, 5), stored("early.md", "blob-2", ada, 2), stored("bob.md", "blob-3", bob, 2))
	put(t, s, other, stored("old.md", "blob-4", ada, 1))
	got := must(s.Workspaces.WrittenBy(ctx, ada))(t)
	if len(got) != 3 || got[0].Path != "old.md" || got[1].Path != "early.md" || got[2].Path != "late.md" || got[1].Conversation != conversation ||
		got[1].Blob != "blob-2" || got[1].WrittenBy != ada {
		t.Errorf("ada's, oldest first: %+v", got)
	}
	expired := must(s.Workspaces.ExpireFiles(ctx, records.Expiry{Before: at(3), Channel: conversation.ChannelID}))(t)
	if !slices.Equal(slices.Sorted(slices.Values(expired)), []string{"blob-2", "blob-3"}) {
		t.Errorf("the channel's written before minute 3: %v", expired)
	}
	erased := must(s.Workspaces.EraseWrittenBy(ctx, ada))(t)
	if !slices.Equal(slices.Sorted(slices.Values(erased)), []string{"blob-1", "blob-4"}) {
		t.Errorf("ada's erased: %v", erased)
	}
	if got := must(s.Workspaces.WrittenBy(ctx, ada))(t); len(got) != 0 {
		t.Errorf("ada's after: %+v", got)
	}
}
