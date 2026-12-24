// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package datasets keeps the data sets of a channel (docs/explanation/data-sets.md):
// small tables with typed columns that a workflow or the API fills, who
// may read them, and the tools a reader's own connection answers instead.
package datasets

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"
)

// ModuleName is the module's name: its schema and fragment.
const ModuleName = "datasets"

// The fixed bounds of a data set.
const (
	MaxColumns = 20
	// MaxKeyBytes bounds the value that names a row, which is indexed.
	MaxKeyBytes = 512
	MaxRowBytes = 4 << 10
	// MaxRowsPerWrite bounds one write, as the contract does.
	MaxRowsPerWrite = 500
	// MaxName bounds a name, in characters.
	MaxName = 80
)

// DataSet is a data set with its settings, without its rows.
type DataSet struct {
	ID        uuid.UUID
	ChannelID uuid.UUID
	Name      string
	Columns   []Column
	// Key is the column whose value names a row; empty for none.
	Key string
	Settings
	// Version counts the changes of its settings, from 1.
	Version int
	// WrittenAt is when rows were last written; zero before the first.
	WrittenAt time.Time
	// WidenedAt is when more people last got to read it; what was written
	// before stays hidden from them. Zero for never.
	WidenedAt time.Time
	// Failure is the last failed update since the last write.
	Failure Failure
	// Minute and Writes count the writes of the current minute.
	Minute time.Time
	Writes int
	// CreatedBy is zero once the account is erased.
	CreatedBy uuid.UUID
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Settings are who reads a data set and, for AudienceOwn, what answers
// each of them.
type Settings struct {
	Audience       Audience
	People, Groups []uuid.UUID
	// Source is set for AudienceOwn alone.
	Source *Source
}

// Audience is who reads a data set's rows.
type Audience string

// The audiences.
const (
	// AudienceChannel is everyone who reads the channel.
	AudienceChannel Audience = "channel"
	// AudienceChosen are chosen people and groups while they read it.
	AudienceChosen Audience = "chosen"
	// AudienceOwn stores no rows: a tool answers each reader with their own
	// connection.
	AudienceOwn Audience = "own"
)

// Failure is why a data set's last update failed.
type Failure struct {
	At     time.Time
	Reason Reason
}

// Reason is a Failure's.
type Reason string

// The reasons.
const (
	// ReasonFailed: the workflow's run failed before it wrote.
	ReasonFailed Reason = "failed"
	// ReasonDetached: its owner has not agreed to the readers.
	ReasonDetached Reason = "detached"
	// ReasonNotAllowed: its owner may not post or read the rows.
	ReasonNotAllowed Reason = "notAllowed"
	// ReasonInvalid: the values do not fit the columns.
	ReasonInvalid Reason = "invalid"
	// ReasonLimit: too many writes a minute.
	ReasonLimit Reason = "limit"
	// ReasonRejected: a person rejected its first write, or nobody
	// accepted it within the retention period.
	ReasonRejected Reason = "rejected"
)

// Row is a row as it was last written.
type Row struct {
	ID        uuid.UUID
	DataSetID uuid.UUID
	// Key is the key column's value; empty without a key column.
	Key   string
	Cells Cells
	// By is whose rights wrote it: the caller's, or the workflow's owner's
	// at that run; zero once the account is erased.
	By uuid.UUID
	// WorkflowID is the workflow that wrote it, zero for the API.
	WorkflowID uuid.UUID
	WrittenAt  time.Time
}

// State is what a caller gets of a data set's rows.
type State string

// The states.
const (
	StateReady       State = "ready"
	StateRestricted  State = "restricted"
	StateAgree       State = "agree"
	StateConnect     State = "connect"
	StateUnavailable State = "unavailable"
)

// View is a data set as a caller may see it. In StateRestricted the
// adapters show nothing of it but its id, and its readers to who manages it.
type View struct {
	DataSet
	State   State
	Manages bool
	Rows    int
	Fillers []Filling
}

// Filling is a workflow that fills a data set, as a View shows it.
type Filling struct {
	Filler
	// Owner is the workflow's owner, whose agreement holds or is waited
	// for; zero for a workflow without one.
	Owner uuid.UUID
	// Name is the workflow's name while it is detached, for a caller who
	// may read the workflow.
	Name string
}

func nameOf(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || utf8.RuneCountInString(name) > MaxName || strings.ContainsFunc(name, func(r rune) bool { return r < ' ' }) {
		return "", fmt.Errorf("%w: name: 1 to %d characters on one line", ErrInvalidInput, MaxName)
	}
	return name, nil
}
