// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workfiles

import (
	"context"
	"io"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Stored is a file as the store keeps it: where its bytes are and whose
// run wrote it last.
type Stored struct {
	File
	Blob      string
	WrittenBy uuid.UUID
}

// Change is what one write does to a workspace: files put, paths
// removed, and, once done, the blobs they replaced, which go after it.
type Change struct {
	Put      []Stored
	Remove   []string
	Replaced []string
}

// Store keeps the workspaces' files; internal/modules/assistant/internal/postgres
// implements it for the api.
type Store interface {
	// Open returns the conversation's workspace, made on first use, and
	// marks it used at.
	Open(ctx context.Context, c Conversation, at time.Time) (uuid.UUID, error)
	Files(ctx context.Context, workspace uuid.UUID) ([]Stored, error)
	// File is ErrNoFile when there is none.
	File(ctx context.Context, workspace uuid.UUID, path string) (Stored, error)
	// Change decides and applies a change under the workspace's lock, so
	// two writes never pass its bounds together; it returns the change
	// with the blobs it replaced, but for versions a legal hold keeps.
	Change(ctx context.Context, workspace uuid.UUID, decide func(current []Stored) (Change, error)) (Change, error)
	// Expired are workspaces unused since before, a batch at a time.
	Expired(ctx context.Context, before time.Time) ([]uuid.UUID, error)
	// Expire deletes the workspace with its files when it is still unused
	// since before, under its lock, and returns the blobs of the files it
	// deleted; deleted is false when it was used since.
	Expire(ctx context.Context, workspace uuid.UUID, before time.Time) (blobs []string, deleted bool, err error)
	// ReleaseKept deletes the old versions of files a legal hold kept and
	// keeps no more, and counts them; the purge takes their bytes.
	ReleaseKept(ctx context.Context) (int, error)
	// Named are those of blobs that a file, or a kept old version, names.
	Named(ctx context.Context, blobs []string) ([]string, error)
	Personal
}

// Blobs is the blob store the bytes are in, which only the api opens.
type Blobs interface {
	Put(ctx context.Context, key string, r io.Reader, meta storage.ObjectMeta) error
	Get(ctx context.Context, key string) (io.ReadCloser, storage.ObjectMeta, error)
	Delete(ctx context.Context, key string) error
}

// Runs read an answer's run; Settings an assistant's switches; Grants
// what the api granted a run, with the key its person asked with.
type (
	Runs interface {
		Run(ctx context.Context, id uuid.UUID) (runs.Run, error)
	}
	Settings interface {
		Settings(ctx context.Context, assistantID uuid.UUID) (assistant.Settings, error)
	}
	Grants interface {
		ToolGrant(ctx context.Context, runID uuid.UUID) (runs.ToolGrant, error)
	}
)

// CommandRun is a running command's answer, assistant and person.
type CommandRun struct {
	ReplyID, AssistantID, RequestedBy uuid.UUID
}

// CommandRuns read a sandbox run of kind command while it runs;
// assistant.ErrNotFound for any other.
type CommandRuns interface {
	CommandRunOf(ctx context.Context, sandboxRunID uuid.UUID) (CommandRun, error)
}

// Chat is what the workspace asks chat: the reply a run writes (as its
// assistant), a conversation's file (as the person who asked) and an
// answer's new file (as its assistant).
type Chat interface {
	Message(ctx context.Context, id uuid.UUID) (chat.MessageView, error)
	Download(ctx context.Context, id uuid.UUID) (chat.Attachment, io.ReadCloser, error)
	AttachToAnswer(ctx context.Context, replyID uuid.UUID, in chat.Upload) (chat.Attachment, error)
}

// Principals give a person's or assistant's principal as they are now.
type Principals interface {
	PrincipalOf(ctx context.Context, userID, keyID uuid.UUID) (identity.Principal, error)
}

// Ports are what the Service works on.
type Ports struct {
	Store    Store
	Blobs    Blobs
	Runs     Runs
	Commands CommandRuns
	Settings Settings
	Grants   Grants
	Chat     Chat
	People   Principals
	// Detect is a file's content type from its first bytes
	// (http.DetectContentType), the type its attachment gets.
	Detect func([]byte) string
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}
