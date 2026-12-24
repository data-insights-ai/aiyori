// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// A document of an end-to-end encrypted conversation
// (docs/explanation/documents-and-polls.md, "Documents, sealed"): the
// members' devices seal its changes and texts, and check each other's; the
// server puts them in one order and bounds them, and reads none.

const (
	// maxSealedCommit bounds a commit's characters: the 256 KiB of steps
	// the devices hold to take a third more as base64.
	maxSealedCommit = 384 << 10
	// MaxSealed bounds any other entry's: a text's 2 MiB as base64, with
	// its comments' ranges.
	MaxSealed = 3 << 20
	// sealedPage is how many sealed entries an export reads at once: each
	// may be a whole text.
	sealedPage = 2
)

// EntryKind is what an entry of a sealed document is.
type EntryKind string

// The kinds of entry. An objection makes no version: it is a member's text
// against that of a snapshot, and a settling chooses between them.
const (
	EntryCommit    EntryKind = "commit"
	EntrySnapshot  EntryKind = "snapshot"
	EntrySettling  EntryKind = "settling"
	EntryObjection EntryKind = "objection"
)

// Entry is something a member's device sealed, as stored.
type Entry struct {
	DocumentID uuid.UUID
	// Version is the one the document has with it; an objection's, the
	// snapshot's it is against.
	Version int
	Kind    EntryKind
	// Ref is the device's own id of it, so one sent twice counts once.
	Ref    uuid.UUID
	Sealed string
	// By is zero once the account is erased.
	By uuid.UUID
	At time.Time
}

// NewEntry is an entry as sent: made on Version, or against the snapshot of
// Version, and sealed in Epoch.
type NewEntry struct {
	Kind    EntryKind
	Version int
	Ref     uuid.UUID
	Schema  int
	Epoch   int64
	Sealed  string
}

// Sealing is what the server knows of a sealed document.
type Sealing struct {
	// Snapshot is the version of the newest snapshot, Epoch the one it was
	// sealed in.
	Snapshot int
	Epoch    int64
	// Settled: somebody chose a text since that snapshot. Contested: a
	// member objected to it and nobody chose yet.
	Settled   bool
	Contested bool
	// Due: half the retention period passed since it and the text changed.
	Due bool
}

// errSealed is an operation of the server on a sealed document's text.
var errSealed = fmt.Errorf("%w: only the members' devices read and write an end-to-end encrypted conversation's documents", ErrConflict)

// errNotSealed is a sealed document's operation on one the server reads.
var errNotSealed = fmt.Errorf("%w: only for a document of an end-to-end encrypted conversation", ErrConflict)

// stale is err, or ErrStaleEpoch for chat's: a device tells it from the
// other conflicts by its type.
func stale(err error) error {
	if errors.Is(err, chat.ErrStaleEpoch) {
		return ErrStaleEpoch
	}
	return err
}

// check refuses an entry that breaks a bound the server can hold to.
func (e NewEntry) check() error {
	most := MaxSealed
	switch e.Kind {
	case EntryCommit:
		most = maxSealedCommit
	case EntrySnapshot, EntrySettling, EntryObjection:
	default:
		return fmt.Errorf("%w: kind", ErrInvalidInput)
	}
	if e.Ref == (uuid.UUID{}) {
		return fmt.Errorf("%w: ref: an id of the entry's own", ErrInvalidInput)
	}
	if e.Sealed == "" || len(e.Sealed) > most || strings.ContainsFunc(e.Sealed, func(r rune) bool { return r < ' ' || r > '~' }) {
		return fmt.Errorf("%w: sealed: 1 to %d printable ASCII characters", ErrInvalidInput, most)
	}
	return checkSchema(e.Schema)
}

// entry is e as stored, the document's next version.
func (e NewEntry) entry(id, by uuid.UUID, at time.Time) Entry {
	out := Entry{DocumentID: id, Version: e.Version + 1, Kind: e.Kind, Ref: e.Ref, Sealed: e.Sealed, By: by, At: at}
	if e.Kind == EntryObjection {
		out.Version = e.Version
	}
	return out
}

// Legible refuses a conversation whose documents the server cannot read, so
// neither can an assistant.
func (s *Service) Legible(ctx context.Context, channelID uuid.UUID) error {
	c, err := s.chat.DocumentsChannel(ctx, channelID)
	if err == nil && c.Encrypted {
		err = errSealed
	}
	return err
}

// sealer lets a person seal an entry of size, which counts against their
// commits a minute like the steps of a commit do. An agent writes nothing
// its devices' keys do not vouch for.
func (s *Service) sealer(ctx context.Context, person uuid.UUID, size int) error {
	kinds, err := s.accounts.Kinds(ctx, []uuid.UUID{person})
	if err != nil {
		return err
	}
	if kinds[person] != identity.KindPerson {
		return fmt.Errorf("%w: a person's device writes in an end-to-end encrypted conversation", ErrForbidden)
	}
	return s.count(ctx, person, 1+size/commitWeight)
}

// sealedOf is a sealed document the caller reads.
func (s *Service) sealedOf(ctx context.Context, id uuid.UUID) (Document, error) {
	d, c, err := s.readable(ctx, id)
	if err == nil && !c.Encrypted {
		err = errNotSealed
	}
	return d, err
}

// SendSealed stores an entry as the document's next version, or an
// objection, and answers it as stored.
func (s *Service) SendSealed(ctx context.Context, id uuid.UUID, in NewEntry) (Entry, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Entry{}, err
	}
	d, err := s.sealedOf(ctx, id)
	if err != nil {
		return Entry{}, err
	}
	if err := in.check(); err != nil {
		return Entry{}, err
	}
	if err := s.sealer(ctx, p.UserID, len(in.Sealed)); err != nil {
		return Entry{}, err
	}
	out := in.entry(id, p.UserID, s.now())
	// The group before the document, as when one is created: its epoch
	// cannot end between the check and the entry.
	err = s.chat.Seal(ctx, d.ChannelID, in.Epoch, func(ctx context.Context, generation int32) error {
		if err := in.belongs(id, generation); err != nil {
			return err
		}
		return s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
			var err error
			out, err = s.place(ctx, tx, out, in)
			return err
		})
	})
	return out, stale(err)
}

// place is e as stored, or the entry its device sent before under its ref.
func (s *Service) place(ctx context.Context, tx Store, e Entry, in NewEntry) (Entry, error) {
	if err := tx.Lock(ctx, e.DocumentID); err != nil {
		return Entry{}, err
	}
	known, err := tx.SealedByRef(ctx, e.DocumentID, e.Ref)
	if errors.Is(err, ErrNotFound) {
		return e, s.order(ctx, tx, e, in)
	}
	if err == nil && (known.By != e.By || known.Kind != e.Kind) {
		err = fmt.Errorf("%w: the ref is another entry's", ErrConflict)
	}
	return known, err
}

// order puts a new entry in its place, on the document locked in tx.
func (s *Service) order(ctx context.Context, tx Store, e Entry, in NewEntry) error {
	d, err := tx.Document(ctx, e.DocumentID)
	if err != nil {
		return err
	}
	all, err := tx.Sealings(ctx, []uuid.UUID{d.ID})
	if err != nil {
		return err
	}
	at := all[d.ID]
	if e.Kind == EntryObjection {
		return object(ctx, tx, d, at, e)
	}
	if err := at.takes(in, d.Version); err != nil {
		return err
	}
	stored, err := tx.AppendSealed(ctx, e, in.Epoch)
	if err != nil {
		return err
	}
	if !stored {
		return ErrBehind
	}
	d.Version = e.Version
	events := []Event{d.event(TextMoved)}
	if e.Kind == EntrySnapshot {
		events = append(events, d.event(Saved))
	}
	return emit(ctx, tx, events)
}

// object keeps e beside the newest snapshot, while nobody chose a text.
func object(ctx context.Context, tx Store, d Document, at Sealing, e Entry) error {
	if e.Version != at.Snapshot || at.Settled {
		return ErrBehind
	}
	stored, err := tx.InsertObjection(ctx, e)
	if err != nil {
		return err
	}
	if !stored {
		return fmt.Errorf("%w: one objection for each member and snapshot", ErrConflict)
	}
	return tx.Emit(ctx, d.event(Objected))
}

// takes refuses an entry that does not follow the document's newest
// version. While members hold different texts, no commit comes on top of
// them, and only a later epoch, whose new members can open neither, brings
// another snapshot: it would hide what the objections are against.
func (at Sealing) takes(in NewEntry, version int) error {
	switch {
	case in.Version != version:
		return ErrBehind
	case at.Contested && in.Kind == EntryCommit:
		return ErrUnsettled
	case at.Contested && in.Kind == EntrySnapshot && in.Epoch == at.Epoch:
		return ErrUnsettled
	case !at.Contested && in.Kind == EntrySettling:
		return ErrBehind
	}
	return nil
}

// Sealed lists up to limit entries, fewer when they are large, after a
// version for a caller who reads the document, and whether others follow;
// ErrBehind when the one after it is no longer kept.
func (s *Service) Sealed(ctx context.Context, id uuid.UUID, after, limit int) ([]Entry, bool, error) {
	d, err := s.sealedOf(ctx, id)
	if err != nil {
		return nil, false, err
	}
	if after > d.Version || after < 0 {
		return nil, false, fmt.Errorf("%w: the document has no version %d", ErrInvalidInput, after)
	}
	entries, err := s.store.SealedAfter(ctx, id, after, min(max(limit, 1), commitPage), commitsBytes)
	if err != nil {
		return nil, false, err
	}
	if len(entries) == 0 {
		if after < d.Version {
			return nil, false, ErrBehind
		}
		return nil, false, nil
	}
	return entries, entries[len(entries)-1].Version < d.Version, nil
}

// Objections lists the objections to a snapshot by their refs, behind
// after, and whether others follow.
func (s *Service) Objections(ctx context.Context, id uuid.UUID, version int, after uuid.UUID) ([]Entry, bool, error) {
	if _, err := s.sealedOf(ctx, id); err != nil {
		return nil, false, err
	}
	page, err := s.store.Objections(ctx, id, version, after, commitPage, commitsBytes)
	if err != nil || len(page) == 0 {
		return nil, false, err
	}
	next, err := s.store.Objections(ctx, id, version, page[len(page)-1].Ref, 1, 1)
	return page, len(next) > 0, err
}

// sealing is d with what the server knows of it, when it is sealed.
func (s *Service) sealing(ctx context.Context, d Document) (Document, error) {
	out, err := s.sealings(ctx, []Document{d})
	return out[0], err
}

func (s *Service) sealings(ctx context.Context, ds []Document) ([]Document, error) {
	ids := make([]uuid.UUID, len(ds))
	for i, d := range ds {
		ids[i] = d.ID
	}
	all, err := s.store.Sealings(ctx, ids)
	for i, d := range ds {
		if at, ok := all[d.ID]; ok {
			ds[i].Sealed = &at
		}
	}
	return ds, err
}

// snapshots are a sealed document's versions: who sealed each, no text.
func (s *Service) snapshots(ctx context.Context, id uuid.UUID, before, limit int) ([]Version, bool, error) {
	limit = paging.Limit(limit)
	items, err := s.store.Snapshots(ctx, id, before, limit+1)
	if err != nil || len(items) <= limit {
		return items, false, err
	}
	return items[:limit], true, nil
}

// envelope is what a sealed entry says in clear of where it belongs, with
// the names the devices write
// (web/src/features/encryption/crypto/documents/entry.ts).
type envelope struct {
	Format     int       `json:"v"`
	Kind       EntryKind `json:"k"`
	Generation int32     `json:"g"`
	Epoch      int64     `json:"e"`
	DocumentID string    `json:"d"`
	Version    int       `json:"b"`
	Ref        string    `json:"r"`
	Schema     int       `json:"m"`
}

// belongs refuses an entry whose envelope says something else than what it
// is sent as, for a group in generation: every device would stop at it, and
// for some reasons to stop none has a text to offer the others, so one
// member's entry could end the document for all. An objection's version is
// the last one its writer accepted, which the server does not know.
func (e NewEntry) belongs(id uuid.UUID, generation int32) error {
	var env envelope
	if err := json.Unmarshal([]byte(e.Sealed), &env); err != nil {
		return fmt.Errorf("%w: sealed: no entry's envelope", ErrInvalidInput)
	}
	want := envelope{
		Format: 1, Kind: e.Kind, Generation: generation, Epoch: e.Epoch, DocumentID: id.String(), Version: e.Version,
		Ref: e.Ref.String(), Schema: e.Schema,
	}
	if e.Kind == EntryObjection && env.Version >= 0 {
		want.Version = env.Version
	}
	if env != want {
		return fmt.Errorf("%w: sealed: its envelope names another kind, group, document, version, ref or schema than the request", ErrInvalidInput)
	}
	return nil
}
