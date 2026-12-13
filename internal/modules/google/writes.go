// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package google

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// Writer is whom a change in a person's Google account is made for: the
// person, in whose account it is, and what asked for it, their key or
// their assistant's run. A change is only ever the person's own (their
// session, their key, or a run they asked and confirmed).
type Writer struct {
	PersonID uuid.UUID
	KeyID    uuid.UUID
	// AssistantID and RunID name the assistant's run that asked, zero
	// for the person themselves.
	AssistantID uuid.UUID
	RunID       uuid.UUID
}

// WriterFrom is the caller as the writer of a change.
func WriterFrom(ctx context.Context) (Writer, error) {
	p, err := identity.PrincipalFrom(ctx)
	return Writer{PersonID: p.UserID, KeyID: p.KeyID}, err
}

// ToolWriter is the person who asked a run as the writer of its tool's
// change.
func ToolWriter(at module.AssistantToolContext) Writer {
	return Writer{PersonID: at.PersonID, AssistantID: at.AssistantID, RunID: at.RunID}
}

// ErrNotAPerson: a change in a Google account is a person's own, never an
// assistant's or another account's.
var ErrNotAPerson = fmt.Errorf("%w: only a person changes their own Google account", ErrForbidden)

// CheckPerson refuses a writer that is no person (an assistant's account
// with a key of its own).
func (s *Service) CheckPerson(ctx context.Context, w Writer) error {
	kinds, err := s.Kinds.Kinds(ctx, []uuid.UUID{w.PersonID})
	if err != nil {
		return err
	}
	if kinds[w.PersonID] != identity.KindPerson {
		return ErrNotAPerson
	}
	return nil
}

// RecordWrite audits a change in a person's Google account by
// identifiers, the account's domain and counts, never its content.
func (s *Service) RecordWrite(ctx context.Context, w Writer, action audit.Action, target, account string, details map[string]string) {
	if s.Audit == nil {
		return
	}
	d := map[string]string{"domain": DomainOf(account)}
	maps.Copy(d, details)
	if w.RunID != (uuid.UUID{}) {
		d["assistant"], d["run"] = w.AssistantID.String(), w.RunID.String()
	}
	s.Audit.Record(ctx, audit.Entry{Action: action, Target: target, Actor: w.PersonID, KeyID: w.KeyID, Details: d})
}

// DomainOf is an address's domain, which an audit names instead of it.
func DomainOf(address string) string {
	_, domain, _ := strings.Cut(address, "@")
	return strings.ToLower(domain)
}
