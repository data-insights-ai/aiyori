// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package documents keeps the documents of a conversation, which several
// people write at once: the server puts their changes in order, moves each
// over those that came first and keeps the text itself
// (docs/explanation/documents-and-polls.md, "Writing together"). It checks
// access through the chat service and reads no other module's tables
// (README.md).
package documents

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/engine"
)

// ModuleName is the module's name: its schema and fragment.
const ModuleName = "documents"

const (
	// MaxTitle is how many characters a title has at most.
	MaxTitle = 200
	// MaxBehind is how many versions back a commit may be made.
	MaxBehind = 1000
	// SchemaVersion is the schema this release reads and writes.
	SchemaVersion = engine.SchemaVersion
)

// Document is a document without its text.
type Document struct {
	ID        uuid.UUID
	ChannelID uuid.UUID
	MessageID uuid.UUID
	Title     string
	// Version counts its commits.
	Version int
	// CreatedBy and UpdatedBy are zero once the account is erased.
	CreatedBy uuid.UUID
	UpdatedBy uuid.UUID
	CreatedAt time.Time
	UpdatedAt time.Time
	// ChannelDocument says it is the one its channel shows first.
	ChannelDocument bool
}

func (d Document) event(c Change) Event {
	return Event{ChannelID: d.ChannelID, DocumentID: d.ID, Version: d.Version, Change: c}
}

// Commit is the steps one sender sent together, as applied.
type Commit struct {
	DocumentID uuid.UUID
	// Version is the one the document has with it.
	Version int
	// Ref is the sender's own id of it, so one sent twice counts once.
	Ref   uuid.UUID
	Steps jsontext.Value
	// By is zero once the account is erased.
	By uuid.UUID
	At time.Time
	// Cause is the workflow run it came from, if one did.
	Cause Cause
}

// NewCommit is a commit as sent: Steps made on the document at Version.
type NewCommit struct {
	Version int
	Ref     uuid.UUID
	Schema  int
	Steps   jsontext.Value
	// Cause is for a workflow's edits, never from what a client sends.
	Cause Cause
}

// title is raw without space around it and in one line.
func title(raw string) (string, error) {
	t := strings.Join(strings.Fields(raw), " ")
	n := utf8.RuneCountInString(t)
	if n == 0 || n > MaxTitle || !utf8.ValidString(t) || strings.ContainsFunc(t, unicode.IsControl) {
		return "", fmt.Errorf("%w: title: 1 to %d characters, no control characters", ErrInvalidInput, MaxTitle)
	}
	return t, nil
}

// checkSchema refuses a client or a stored text of another schema than
// this release's.
func checkSchema(n int) error {
	switch {
	case n < SchemaVersion:
		return ErrOutdated
	case n > SchemaVersion:
		return ErrNewer
	}
	return nil
}

// The errors of the module; the HTTP adapter maps each to a status. Errors
// of the chat service (no access to a conversation, an archived one) pass
// through as they are.
var (
	// ErrNotFound: the document does not exist, or the caller may not read
	// its conversation (the two look the same from outside).
	ErrNotFound = errors.New("documents: not found")
	// ErrForbidden: the caller reads it but may not do this.
	ErrForbidden = errors.New("documents: not allowed")
	// ErrInvalidInput: a field is malformed or a commit breaks a rule.
	ErrInvalidInput = errors.New("documents: invalid input")
	// ErrConflict: the change clashes with the current state.
	ErrConflict = errors.New("documents: conflict")
	// ErrStale: the policy changed since the version the change names.
	ErrStale = errors.New("documents: the policy changed since")
	// ErrChanged: an edit of blocks that read otherwise by now, which its
	// text names.
	ErrChanged = errors.New("documents: these blocks changed since")
	// ErrTaken: the store has an edit of this id already.
	ErrTaken = errors.New("documents: an edit of this id is kept already")
	// ErrBehind: the commit was made too far back to move, or the commits
	// asked for are gone; the client catches up itself.
	ErrBehind = errors.New("documents: too far behind")
	// ErrOutdated: the client writes an older schema than the server.
	ErrOutdated = errors.New("documents: the client's schema is outdated")
	// ErrNewer: a later release wrote the document, or the client does.
	ErrNewer = errors.New("documents: written by a later release")
	// ErrTooMany: the person sent more commits than the policy allows.
	ErrTooMany = errors.New("documents: too many changes")
)
