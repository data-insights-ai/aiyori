// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"encoding/json/v2"
	"fmt"
	"uuid"
)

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
