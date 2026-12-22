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
	// Messages reads the held messages with ids after after, by id.
	Messages(ctx context.Context, hold chat.Hold, channelID, after uuid.UUID) iter.Seq2[records.HeldMessage, error]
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

// partBytes is how much the files of one part's messages hold before the
// next message begins another, so writing one part, which a step does not
// interrupt, stays short.
const partBytes = 256 << 20

// writer is one export while a step writes on it.
type writer struct {
	ctx  context.Context
	src  Source
	head head
	zip  *archive
	// files are the manifest's, directory the zip directory's records and
	// people the accounts named, of all steps; logged is how many of files
	// earlier steps wrote, met which of people this step met first.
	files     []File
	logged    int
	directory []byte
	people    map[uuid.UUID]Person
	met       []uuid.UUID
	// names are the entries written, so none is written twice.
	names map[string]bool
}

// next writes what comes next: the hold and the list of its conversations,
// then a part of a conversation at a time, then the people; done says
// that only the manifest is missing.
func (x *writer) next() (done bool, err error) {
	at := &x.head.At
	switch {
	case !at.Listed:
		if err := x.jsonEntry("hold.json", x.head.Request.Hold); err != nil {
			return false, err
		}
		ids, err := x.src.Conversations(x.ctx, x.head.Request.Hold.Rule())
		if err != nil {
			return false, fmt.Errorf("list the conversations: %w", err)
		}
		x.head.Conversations, at.Listed = ids, true
		return false, nil
	case at.Conversation < len(x.head.Conversations):
		id := x.head.Conversations[at.Conversation]
		if err := x.conversation(id, at); err != nil {
			return false, fmt.Errorf("conversation %s: %w", id, err)
		}
		return false, nil
	default:
		return true, x.peopleEntry()
	}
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
	w, err := x.zip.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: x.head.Request.CreatedAt})
	if err != nil {
		return err
	}
	h := &hashed{w: w, h: sha256.New()}
	if err := fill(h); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	x.files = append(x.files, File{Path: name, Size: h.size, SHA256: hex.EncodeToString(h.h.Sum(nil))})
	return nil
}

// quarantine marks the manifest's entry of name, once written.
func (x *writer) quarantine(name string) {
	for i := range x.files {
		if x.files[i].Path == name {
			x.files[i].Quarantined = true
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
	r := x.head.Request
	raw, err := json.Marshal(Manifest{
		Format: Format, HoldID: r.Hold.ID, ExportID: r.ExportID, CreatedAt: r.CreatedAt, KeyID: signer.KeyID(), Algorithm: Algorithm, Files: x.files,
	})
	if err != nil {
		return err
	}
	for _, f := range []struct {
		name string
		body []byte
	}{{ManifestName, raw}, {SignatureName, signer.Sign(raw)}} {
		name, body := f.name, f.body
		w, err := x.zip.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store, Modified: x.head.Request.CreatedAt})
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
			x.met = append(x.met, id)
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
