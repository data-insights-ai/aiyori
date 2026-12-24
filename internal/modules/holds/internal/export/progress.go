// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package export

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding"
	"encoding/json/v2"
	"errors"
	"fmt"
	"hash"
	"io"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage"

	"github.com/data-insights-ai/aiyori/internal/module/blobparts"
)

// An export is written in steps, each within a time budget, so one of any
// size ends and a restart loses one step's work at most. After each step
// the blob store holds, beside the file's parts, what the next needs: its
// head, how far the export is, and the step's log, what the step added to
// the lists the last step writes. Export.Steps names the last step that
// counts: saving it is what commits a step.

// head is how far an export is after a step.
type head struct {
	Request Request `json:"request"`
	// Conversations are the export's, listed once by the first step.
	Conversations []uuid.UUID `json:"conversations"`
	At            position    `json:"at"`
	Summary       Summary     `json:"summary"`
	// Size is the file's so far and Sum the state of its SHA-256; Parts
	// are stored, Tail is what the next part begins with.
	Size  int64  `json:"size"`
	Sum   []byte `json:"sum"`
	Parts int    `json:"parts"`
	Tail  []byte `json:"tail"`
}

// position is what an export writes next: part Part of conversation
// Conversation, with the messages after After. Before the first come its
// channel.json (Opened) and what the modules keep of it: part KeptPart of
// module Kept's file, with the items after KeptAfter.
type position struct {
	Listed       bool      `json:"listed"`
	Conversation int       `json:"conversation"`
	Part         int       `json:"part"`
	After        uuid.UUID `json:"after"`
	Opened       bool      `json:"opened"`
	Kept         int       `json:"kept"`
	KeptPart     int       `json:"keptPart"`
	KeptAfter    string    `json:"keptAfter"`
}

// stepLog is what one step added: files to the manifest, records to the
// zip's directory and the people it met.
type stepLog struct {
	Files     []File   `json:"files"`
	Directory []byte   `json:"directory"`
	People    []Person `json:"people"`
}

// headKey is where the head after steps steps is: two take turns, so the
// one that counts stays until the next is saved.
func headKey(id uuid.UUID, steps int) string {
	return fmt.Sprintf("holds/exports/%s/head-%d", id, steps%2)
}

func logKey(id uuid.UUID) blobparts.Key {
	return func(i int) string { return fmt.Sprintf("holds/exports/%s/log-%06d", id, i) }
}

// begin is the writer of an export's first step.
func (s *Service) begin(ctx context.Context, req Request) *writer {
	return s.writer(ctx, req.ExportID, head{Request: req}, sha256.New())
}

func (s *Service) writer(ctx context.Context, id uuid.UUID, h head, sum hash.Hash) *writer {
	out := blobparts.Resume(ctx, s.p.Blobs, partKey(id), h.Parts, h.Tail)
	x := &writer{ctx: ctx, src: s.p.Source, head: h, zip: openArchive(out, sum, h.Size), people: map[uuid.UUID]Person{}, names: map[string]bool{}}
	for _, p := range h.Request.Hold.Custodians {
		x.people[p.ID] = p
	}
	return x
}

// resume is the writer of the step after the e.Steps that count.
func (s *Service) resume(ctx context.Context, e Export) (*writer, error) {
	var h head
	if err := s.load(ctx, headKey(e.ID, e.Steps), &h); err != nil {
		return nil, err
	}
	sum := sha256.New()
	if err := sum.(encoding.BinaryUnmarshaler).UnmarshalBinary(h.Sum); err != nil {
		return nil, fmt.Errorf("the export's hash so far: %w", err)
	}
	x := s.writer(ctx, e.ID, h, sum)
	for i := range e.Steps {
		var l stepLog
		if err := s.load(ctx, logKey(e.ID)(i), &l); err != nil {
			return nil, err
		}
		x.files, x.directory = append(x.files, l.Files...), append(x.directory, l.Directory...)
		for _, p := range l.People {
			x.people[p.ID] = p
		}
	}
	for _, f := range x.files {
		x.names[f.Path] = true
	}
	x.logged = len(x.files)
	return x, nil
}

// save stores the step x wrote as step n (from 1) and returns how many
// parts of the file are stored.
func (s *Service) save(ctx context.Context, id uuid.UUID, x *writer, n int) (int, error) {
	directory, err := x.zip.endStep()
	if err != nil {
		return 0, err
	}
	l := stepLog{Files: x.files[x.logged:], Directory: directory}
	for _, p := range x.met {
		l.People = append(l.People, x.people[p])
	}
	h := x.head
	h.Size, h.Parts, h.Tail = x.zip.size, x.zip.out.Parts(), x.zip.out.Tail()
	if h.Sum, err = x.zip.sum.(encoding.BinaryMarshaler).MarshalBinary(); err != nil {
		return 0, err
	}
	if err := s.store(ctx, logKey(id)(n-1), l); err != nil {
		return 0, err
	}
	return h.Parts, s.store(ctx, headKey(id, n), h)
}

func (s *Service) load(ctx context.Context, key string, v any) error {
	r, _, err := s.p.Blobs.Get(ctx, key)
	if err != nil {
		return fmt.Errorf("read the export's progress: %w", err)
	}
	defer func() { _ = r.Close() }()
	b, err := io.ReadAll(r)
	if err != nil {
		return fmt.Errorf("read the export's progress: %w", err)
	}
	return json.Unmarshal(b, v)
}

func (s *Service) store(ctx context.Context, key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := s.p.Blobs.Put(ctx, key, bytes.NewReader(b), storage.ObjectMeta{ContentType: "application/json"}); err != nil {
		return fmt.Errorf("store the export's progress: %w", err)
	}
	return nil
}

// deleteProgress removes what the steps kept beside the file.
func (s *Service) deleteProgress(ctx context.Context, e Export) error {
	errs := []error{deleteAll(ctx, s.p.Blobs, logKey(e.ID), e.Steps)}
	for i := range 2 {
		if err := s.p.Blobs.Delete(ctx, headKey(e.ID, i)); err != nil && !errors.Is(err, storage.ErrObjectNotFound) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
