// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module

import (
	"context"
	"iter"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
)

// Personal is a module's part of what the workspace keeps about a person
// (docs/adr/0016-retention-and-personal-data.md): compliance asks every
// registered part for the export, the erasure and the retention, in the
// order of the module list.
type Personal struct {
	// None says why the module keeps nothing about a person. A module sets
	// it or Export and Erase, never both.
	None string
	// Stage is when Erase runs, against the core's own steps.
	Stage Stage
	// Prepare reads, before identity ends the account, what Erase needs
	// afterwards (the assistants a person owned, which identity hands to
	// the organization); compliance keeps it, as JSON, with the recorded
	// deletion. Nil when Erase needs nothing kept.
	Prepare func(ctx context.Context, person uuid.UUID) ([]byte, error)
	// Traces removes, for a demo visitor and before any Erase, what the
	// module keeps of the visitor's messages and channels while they still
	// name it. Nil when it keeps none.
	Traces func(ctx context.Context, e Erasure) error
	// Erase removes the person from the module. It may run again for the
	// same person: a deletion that stopped half way is finished later.
	Erase func(ctx context.Context, e Erasure) error
	// Export reads the person's data; the returned function writes its
	// fields into the export while the file streams, so what is long
	// stays a sequence read as it is written.
	Export func(ctx context.Context, person uuid.UUID) (func(ExportWriter), error)
	// Retain applies the retention to what the module keeps of messages
	// and its own periods; nil when it has none.
	Retain func(ctx context.Context, r Retention) (Removed, error)
}

// Keeps reports whether the part holds a person's data, which
// compliance then exports, erases and expires.
func (p Personal) Keeps() bool { return p.None == "" }

// problem is what keeps the declaration from being whole, "" for none.
func (p Personal) problem() string {
	functions := p.Prepare != nil || p.Traces != nil || p.Erase != nil || p.Export != nil || p.Retain != nil
	switch {
	case p.None != "" && functions:
		return "Personal.None says it keeps no person's data, yet it has functions"
	case p.None == "" && (p.Erase == nil || p.Export == nil):
		return "declares no personal data: Personal.None, or Export and Erase"
	}
	return ""
}

// Stage orders a part's erasure against the core's steps.
type Stage int

const (
	// StageData runs after the core's chat and notifications: most parts.
	StageData Stage = iota
	// StageActing runs before the core's chat, for what acts in the
	// person's name (scheduled messages, webhooks), so nothing is posted
	// as them afterwards.
	StageActing
)

// Erasure is a deletion of an account in progress.
type Erasure struct {
	Person uuid.UUID
	// Visitor marks a demo visitor's erasure, whose traces go too; Trace
	// is what chat's erasure of it will remove.
	Visitor bool
	Trace   records.VisitorTrace
	// Kept is what the part's Prepare returned when the deletion began.
	Kept []byte
}

// Retention is one sweep's periods.
type Retention struct {
	Now time.Time
	// Expiries are the messages the sweep removes: the workspace's period
	// (Channel zero) and each channel's own; chat keeps what legal holds
	// cover, a part its own records by these periods alone.
	Expiries []records.Expiry
}

// Removed counts what a sweep removed, by what it was.
type Removed map[string]int

// ExportWriter writes the export's top-level fields in order, each a
// list; it keeps its first error and writes nothing after it.
type ExportWriter interface {
	Items(name string, items iter.Seq2[any, error])
}

// PersonalPart is a registered module's personal data, by its name.
type PersonalPart struct {
	Module string
	Personal
}

// Each turns a sequence into the export's items, each by to.
func Each[T, V any](seq iter.Seq2[T, error], to func(T) V) iter.Seq2[any, error] {
	return func(yield func(any, error) bool) {
		for item, err := range seq {
			if err != nil {
				yield(nil, err)
				return
			}
			if !yield(to(item), nil) {
				return
			}
		}
	}
}

// All turns a slice into the export's items, each by to.
func All[T, V any](items []T, to func(T) V) iter.Seq2[any, error] {
	return func(yield func(any, error) bool) {
		for _, item := range items {
			if !yield(to(item), nil) {
				return
			}
		}
	}
}
