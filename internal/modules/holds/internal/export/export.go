// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package export writes a legal hold's export (the holds module,
// docs/explanation/legal-holds.md): one zip with the hold, its
// conversations' messages as JSON Lines with every version, deletion,
// reaction and file, the people they name, an RSMF 2.0 rendering of each
// conversation for review tools, and a manifest of every file's SHA-256
// that the server signs. Verify checks one.
package export

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"io"
	"iter"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
)

// Source is what the export reads: chat's held records, the accounts it
// names and the audit log's changes of members.
type Source interface {
	// Conversations lists the conversations of the hold's export.
	Conversations(ctx context.Context, hold chat.Hold) ([]uuid.UUID, error)
	Conversation(ctx context.Context, id uuid.UUID) (chat.Channel, []chat.Member, error)
	Messages(ctx context.Context, hold chat.Hold, channelID uuid.UUID) iter.Seq2[records.HeldMessage, error]
	OpenFile(ctx context.Context, a chat.Attachment) (io.ReadCloser, error)
	// Kept lists the files of what the modules keep of the conversation
	// outside its messages (its record), those with content only.
	Kept(ctx context.Context, hold chat.Hold, channelID uuid.UUID) ([]KeptFile, error)
	People(ctx context.Context, ids []uuid.UUID) ([]Person, error)
	// MemberHistory lists who was added to or removed from a channel and
	// when, oldest first, as the audit log keeps it.
	MemberHistory(ctx context.Context, channelID uuid.UUID) ([]MemberChange, error)
}

// Hold is the hold an export is of.
type Hold struct {
	ID          uuid.UUID   `json:"id"`
	Matter      string      `json:"matter"`
	Description string      `json:"description,omitempty"`
	Custodians  []Person    `json:"custodians"`
	Channels    []uuid.UUID `json:"channels"`
	From        time.Time   `json:"from,omitzero"`
	To          time.Time   `json:"to,omitzero"`
	CreatedAt   time.Time   `json:"createdAt"`
	ReleasedAt  time.Time   `json:"releasedAt,omitzero"`
}

// Rule is what the hold keeps, as chat applies it.
func (h Hold) Rule() chat.Hold {
	c := make([]uuid.UUID, len(h.Custodians))
	for i, p := range h.Custodians {
		c[i] = p.ID
	}
	return chat.Hold{ID: h.ID, Channels: h.Channels, Custodians: c, From: h.From, To: h.To}
}

// Person is an account the export names.
type Person struct {
	ID    uuid.UUID `json:"id"`
	Name  string    `json:"name"`
	Email string    `json:"email,omitempty"`
	Kind  string    `json:"kind,omitempty"`
}

// MemberChange is one change of a channel's members.
type MemberChange struct {
	At     time.Time `json:"at"`
	Added  bool      `json:"added"`
	UserID uuid.UUID `json:"userId"`
	By     uuid.UUID `json:"by,omitzero"`
}

// Request is one export to write.
type Request struct {
	ExportID  uuid.UUID
	Hold      Hold
	CreatedAt time.Time
}

// Summary is what an export holds.
type Summary struct {
	Messages, Files, Conversations int
}

// EventsPerFile is the most events one RSMF file holds; a longer
// conversation is split into parts of one event collection.
const EventsPerFile = 10000

// writer is one export being written.
type writer struct {
	ctx      context.Context
	src      Source
	zw       *zip.Writer
	req      Request
	manifest Manifest
	people   map[uuid.UUID]Person
	sum      Summary
	// names are the entries written, so none is written twice.
	names map[string]bool
}

// Write writes the export of req to w, signed by signer.
func Write(ctx context.Context, w io.Writer, src Source, req Request, signer Signer) (Summary, error) {
	x := &writer{ctx: ctx, src: src, zw: zip.NewWriter(w), req: req, people: map[uuid.UUID]Person{}, names: map[string]bool{},
		manifest: Manifest{Format: Format, HoldID: req.Hold.ID, ExportID: req.ExportID, CreatedAt: req.CreatedAt, KeyID: signer.KeyID(), Algorithm: Algorithm}}
	for _, p := range req.Hold.Custodians {
		x.people[p.ID] = p
	}
	if err := x.jsonEntry("hold.json", req.Hold); err != nil {
		return x.sum, err
	}
	ids, err := src.Conversations(ctx, req.Hold.Rule())
	if err != nil {
		return x.sum, fmt.Errorf("list the conversations: %w", err)
	}
	for _, id := range ids {
		if err := x.conversation(id); err != nil {
			return x.sum, fmt.Errorf("conversation %s: %w", id, err)
		}
	}
	if err := x.peopleEntry(); err != nil {
		return x.sum, err
	}
	if err := x.sign(signer); err != nil {
		return x.sum, err
	}
	return x.sum, x.zw.Close()
}

// entry writes one file of the export through fill and lists it in the
// manifest.
func (x *writer) entry(name string, fill func(io.Writer) error) error {
	if err := x.ctx.Err(); err != nil {
		return err
	}
	// What Verify refuses is never written: an unsafe or repeated name.
	if err := CheckName(name); err != nil {
		return err
	}
	if x.names[name] || name == ManifestName || name == SignatureName {
		return fmt.Errorf("holds/export: %s written twice", name)
	}
	x.names[name] = true
	w, err := x.zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: x.req.CreatedAt})
	if err != nil {
		return err
	}
	h := &hashed{w: w, h: sha256.New()}
	if err := fill(h); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	x.manifest.Files = append(x.manifest.Files, File{Path: name, Size: h.size, SHA256: hex.EncodeToString(h.h.Sum(nil))})
	return nil
}

// quarantine marks the manifest's entry of name, once written.
func (x *writer) quarantine(name string) {
	for i := range x.manifest.Files {
		if x.manifest.Files[i].Path == name {
			x.manifest.Files[i].Quarantined = true
		}
	}
}

func (x *writer) jsonEntry(name string, v any) error {
	return x.entry(name, func(w io.Writer) error { return json.MarshalWrite(w, v) })
}

// writeLine writes v as one line of JSON.
func writeLine(w io.Writer, v any) error {
	if err := json.MarshalWrite(w, v); err != nil {
		return err
	}
	_, err := io.WriteString(w, "\n")
	return err
}

// sign writes the manifest and its signature, which the manifest does not
// list.
func (x *writer) sign(signer Signer) error {
	raw, err := json.Marshal(x.manifest)
	if err != nil {
		return err
	}
	for _, f := range []struct {
		name string
		body []byte
	}{{ManifestName, raw}, {SignatureName, signer.Sign(raw)}} {
		name, body := f.name, f.body
		w, err := x.zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store, Modified: x.req.CreatedAt})
		if err != nil {
			return err
		}
		if _, err := w.Write(body); err != nil {
			return err
		}
	}
	return nil
}

// known looks up the accounts of ids the export has not named yet.
func (x *writer) known(ids []uuid.UUID) error {
	var missing []uuid.UUID
	for _, id := range ids {
		if _, ok := x.people[id]; !ok && id != (uuid.UUID{}) {
			missing = append(missing, id)
			x.people[id] = Person{ID: id}
		}
	}
	if len(missing) == 0 {
		return nil
	}
	found, err := x.src.People(x.ctx, missing)
	for _, p := range found {
		x.people[p.ID] = p
	}
	return err
}

// peopleEntry writes every account the export named, by id.
func (x *writer) peopleEntry() error {
	return x.entry("people.jsonl", func(w io.Writer) error {
		for _, id := range sortedIDs(x.people) {
			if err := writeLine(w, x.people[id]); err != nil {
				return err
			}
		}
		return nil
	})
}
