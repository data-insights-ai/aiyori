// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workfiles

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// Service is the api's side of the workspaces: what the internal routes
// answer for the work role, the expiry round and the personal data.
type Service struct {
	p      Ports
	bounds Bounds
}

// NewService returns the workspaces within b.
func NewService(p Ports, b Bounds) *Service {
	if p.Now == nil {
		p.Now = time.Now
	}
	return &Service{p: p, bounds: b}
}

// List returns the files of the run's workspace, by path.
func (s *Service) List(ctx context.Context, runID uuid.UUID) ([]File, error) {
	at, err := s.ofRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	stored, err := s.p.Store.Files(ctx, at.workspace)
	if err != nil {
		return nil, err
	}
	out := make([]File, len(stored))
	for i, f := range stored {
		out[i] = f.File
	}
	return out, nil
}

// Read returns a file of the run's workspace with its bytes.
func (s *Service) Read(ctx context.Context, runID uuid.UUID, p string) (File, []byte, error) {
	at, err := s.ofRun(ctx, runID)
	if err != nil {
		return File{}, nil, err
	}
	if p, err = CleanPath(p); err != nil {
		return File{}, nil, err
	}
	f, err := s.p.Store.File(ctx, at.workspace, p)
	if err != nil {
		return File{}, nil, err
	}
	content, err := s.bytes(ctx, f)
	return f.File, content, err
}

// Write creates or replaces a file of the run's workspace, as written
// for the person who asked.
func (s *Service) Write(ctx context.Context, runID uuid.UUID, p string, content []byte) (File, error) {
	at, err := s.ofRun(ctx, runID)
	if err != nil {
		return File{}, err
	}
	if at.held {
		return File{}, ErrHeld
	}
	if p, err = CleanPath(p); err != nil {
		return File{}, err
	}
	if err := s.change(ctx, at, []Content{{Path: p, Content: content}}, nil); err != nil {
		return File{}, err
	}
	return File{Path: p, Size: int64(len(content)), UpdatedAt: s.p.Now()}, nil
}

// Attachment reads a file of the run's conversation as the person who
// asked reads it now, with the key they asked with (the run's grant,
// ofRun):
// only one of the run's channel, within MaxFileBytes.
func (s *Service) Attachment(ctx context.Context, runID, fileID uuid.UUID) (chat.Attachment, []byte, error) {
	at, err := s.ofRun(ctx, runID)
	if err != nil {
		return chat.Attachment{}, nil, err
	}
	p, err := at.asker.Doing(identity.ScopeChatRead)
	if err != nil {
		return chat.Attachment{}, nil, assistant.ErrNotFound
	}
	att, body, err := s.p.Chat.Download(identity.WithPrincipal(ctx, p), fileID)
	if err != nil {
		return chat.Attachment{}, nil, assistant.ErrNotFound
	}
	defer func() { _ = body.Close() }()
	if att.ChannelID != at.channelID || att.Size > MaxFileBytes {
		return chat.Attachment{}, nil, assistant.ErrNotFound
	}
	content, err := io.ReadAll(io.LimitReader(body, MaxFileBytes+1))
	if err != nil || len(content) > MaxFileBytes {
		return chat.Attachment{}, nil, errors.Join(err, assistant.ErrNotFound)
	}
	return att, content, nil
}

// Attach attaches files of the run's workspace to its answer, as its
// assistant, through chat's upload: at most MaxAttach, each under its
// name, its type read from its bytes.
func (s *Service) Attach(ctx context.Context, runID uuid.UUID, paths []string) ([]uuid.UUID, error) {
	at, err := s.ofRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 || len(paths) > MaxAttach {
		return nil, ErrPath
	}
	var ids []uuid.UUID
	for _, p := range paths {
		if p, err = CleanPath(p); err != nil {
			return ids, err
		}
		f, err := s.p.Store.File(ctx, at.workspace, p)
		if err != nil {
			return ids, err
		}
		content, err := s.bytes(ctx, f)
		if err != nil {
			return ids, err
		}
		att, err := s.p.Chat.AttachToAnswer(s.asAssistant(ctx, at.assistantID), at.replyID, chat.Upload{
			Name: path.Base(p), ContentType: s.p.Detect(content[:min(len(content), 512)]), Body: bytes.NewReader(content),
		})
		if err != nil {
			return ids, err
		}
		ids = append(ids, att.ID)
	}
	return ids, nil
}

// Contents are the files of a running command's workspace with their
// bytes, which the work role copies into its sandbox.
func (s *Service) Contents(ctx context.Context, sandboxRunID uuid.UUID) ([]Content, error) {
	at, err := s.ofCommand(ctx, sandboxRunID)
	if err != nil {
		return nil, err
	}
	stored, err := s.p.Store.Files(ctx, at.workspace)
	if err != nil {
		return nil, err
	}
	out := make([]Content, len(stored))
	for i, f := range stored {
		if out[i].Content, err = s.bytes(ctx, f); err != nil {
			return nil, err
		}
		out[i].Path = f.Path
	}
	return out, nil
}

// Apply puts what a running command changed into its workspace and
// removes what it removed, all or nothing within the bounds.
func (s *Service) Apply(ctx context.Context, sandboxRunID uuid.UUID, puts []Content, removes []string) error {
	at, err := s.ofCommand(ctx, sandboxRunID)
	if err != nil {
		return err
	}
	if at.held {
		return ErrHeld
	}
	for i := range puts {
		if puts[i].Path, err = CleanPath(puts[i].Path); err != nil {
			return err
		}
	}
	for i := range removes {
		if removes[i], err = CleanPath(removes[i]); err != nil {
			return err
		}
	}
	return s.change(ctx, at, puts, removes)
}

// change stores the new bytes first, then changes the files under the
// workspace's lock within its bounds, then deletes the bytes they
// replaced. A refused change deletes the bytes it stored.
func (s *Service) change(ctx context.Context, at place, puts []Content, removes []string) error {
	now := s.p.Now()
	stored := make([]Stored, 0, len(puts))
	drop := func(blobs []string) {
		for _, b := range blobs {
			_ = s.p.Blobs.Delete(context.WithoutCancel(ctx), b)
		}
	}
	var uploaded []string
	for _, c := range puts {
		if len(c.Content) > MaxFileBytes {
			drop(uploaded)
			return ErrFull
		}
		key := blobPrefix + at.workspace.String() + "/" + uuid.NewV7().String()
		meta := storage.ObjectMeta{ContentType: "application/octet-stream", Size: int64(len(c.Content))}
		if err := s.p.Blobs.Put(ctx, key, bytes.NewReader(c.Content), meta); err != nil {
			drop(uploaded)
			return fmt.Errorf("store a workspace file: %w", err)
		}
		uploaded = append(uploaded, key)
		stored = append(stored, Stored{Path: c.Path, Size: int64(len(c.Content)), UpdatedAt: now, Blob: key, WrittenBy: at.requestedBy})
	}
	done, err := s.p.Store.Change(ctx, at.workspace, func(current []Stored) (Change, error) {
		return fit(current, stored, removes, s.bounds.MaxBytes)
	})
	if err != nil {
		drop(uploaded)
		return err
	}
	drop(done.Replaced)
	return nil
}

// fit is the change of current by puts and removes, or ErrFull when the
// workspace would hold more than MaxFiles files or maxBytes in all. A
// removed path that is not there is left out.
func fit(current, puts []Stored, removes []string, maxBytes int64) (Change, error) {
	sizes := map[string]int64{}
	for _, f := range current {
		sizes[f.Path] = f.Size
	}
	ch := Change{Put: puts}
	for _, p := range removes {
		if _, ok := sizes[p]; ok {
			delete(sizes, p)
			ch.Remove = append(ch.Remove, p)
		}
	}
	for _, f := range puts {
		sizes[f.Path] = f.Size
	}
	var total int64
	for _, n := range sizes {
		total += n
	}
	if len(sizes) > MaxFiles || total > maxBytes {
		return Change{}, ErrFull
	}
	if clashes(sizes) {
		return Change{}, ErrPath
	}
	return ch, nil
}

// clashes reports whether a path is also a folder of another, as "a" and
// "a/b": a sandbox's copy could not hold both.
func clashes(paths map[string]int64) bool {
	for p := range paths {
		for dir := path.Dir(p); dir != "."; dir = path.Dir(dir) {
			if _, ok := paths[dir]; ok {
				return true
			}
		}
	}
	return false
}

// bytes reads a stored file's bytes.
func (s *Service) bytes(ctx context.Context, f Stored) ([]byte, error) {
	body, _, err := s.p.Blobs.Get(ctx, f.Blob)
	if err != nil {
		return nil, fmt.Errorf("read a workspace file: %w", err)
	}
	defer func() { _ = body.Close() }()
	return io.ReadAll(io.LimitReader(body, MaxFileBytes))
}

// Sweep deletes the workspaces unused for the TTL, the old versions no
// legal hold keeps any more and the bytes nothing names (purge); it
// returns how many of them went.
func (s *Service) Sweep(ctx context.Context) (int, error) {
	n, err := s.expire(ctx)
	if err != nil {
		return n, err
	}
	released, err := s.p.Store.ReleaseKept(ctx)
	if n += released; err != nil {
		return n, err
	}
	purged, err := s.purge(ctx, s.p.Now().Add(-orphanAge))
	return n + purged, err
}

// expire deletes the workspaces unused for the TTL: the rows first, each
// under its lock and only while still unused (a conversation that came
// back keeps its files), then the bytes of what went. Bytes whose
// deletion failed are left over, which purge deletes later.
func (s *Service) expire(ctx context.Context) (int, error) {
	before := s.p.Now().Add(-s.bounds.TTL)
	ids, err := s.p.Store.Expired(ctx, before)
	if err != nil {
		return 0, err
	}
	n := 0
	var failed []error
	for _, id := range ids {
		blobs, deleted, err := s.p.Store.Expire(ctx, id, before)
		if err != nil {
			return n, err
		}
		if deleted {
			n++
		}
		for _, b := range blobs {
			if err := s.p.Blobs.Delete(ctx, b); err != nil {
				failed = append(failed, fmt.Errorf("delete a workspace file: %w", err))
			}
		}
	}
	return n, errors.Join(failed...)
}
