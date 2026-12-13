// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package holdstest

import (
	"context"
	"iter"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/holds"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/export"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/members"
)

// Harness is the holds service and its export part on the real chat core
// and its records part, on fakes: chat asks the holds service which holds
// are in force, as it does in the api.
type Harness struct {
	*chattest.Stack
	Records     *records.Service
	Holds       *holds.Service
	Exports     *export.Service
	Store       *Store
	ExportStore *Exports
	People      *Accounts
	Signer      export.Signer
	// Members is the kept membership history; Log the audit log it copies
	// from, which a test prunes.
	Members     *members.Service
	MemberStore *MemberStore
	Log         *Log
}

// NewHarness builds the harness.
func NewHarness(t *testing.T) *Harness {
	s := chattest.NewStack(t)
	h := &Harness{
		Stack: s, Records: records.New(s.Service, s.Store),
		People: &Accounts{users: map[uuid.UUID]identity.User{}}, Signer: export.NewSigner("test secret"),
	}
	h.Store, h.ExportStore = New()
	h.Holds = holds.NewService(holds.Ports{Store: h.Store, Chats: h.Records, Accounts: h.People, Audit: s.Audit, Now: func() time.Time { return s.Now }})
	h.Log, h.MemberStore = &Log{R: s.Audit}, &MemberStore{}
	h.Members = members.NewService(members.Ports{Store: h.MemberStore, Log: h.Log, Holds: h.Holds, Chats: h.Records})
	h.Exports = export.NewService(export.Ports{
		Store: h.ExportStore, Blobs: s.Blobs, Signer: h.Signer, Recipients: h.People, Audit: s.Audit, Now: func() time.Time { return s.Now },
		Source: export.Sources{Chats: h.Records, Accounts: h.People, Members: h.Members},
	})
	s.Service.SetHolds(h.Holds)
	return h
}

// Person returns the context of a new person of role, named.
func (h *Harness) Person(role identity.Role, name string) (context.Context, uuid.UUID) {
	ctx, id := h.Stack.Person(role)
	h.People.add(identity.User{ID: id, Kind: identity.KindPerson, Role: role, DisplayName: name, Email: strings.ToLower(name) + "@example.com"})
	return ctx, id
}

// Compliance returns the context of a new compliance account.
func (h *Harness) Compliance() (context.Context, uuid.UUID) {
	return h.Person(identity.RoleCompliance, "Clara")
}

// Accounts is identity as the module asks it.
type Accounts struct {
	mu    sync.Mutex
	users map[uuid.UUID]identity.User
	// Read runs once, after the next AccountsOf answered.
	Read func()
	// Down fails AccountsOf while set.
	Down error
}

func (a *Accounts) add(u identity.User) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.users[u.ID] = u
}

// Erase makes the account as identity leaves an erased one: no address.
func (a *Accounts) Erase(id uuid.UUID) {
	a.mu.Lock()
	defer a.mu.Unlock()
	u := a.users[id]
	u.Email, u.DisplayName = "", "Removed account"
	a.users[id] = u
}

// AccountsOf implements holds.Accounts.
func (a *Accounts) AccountsOf(_ context.Context, ids []uuid.UUID) ([]identity.User, error) {
	a.mu.Lock()
	if a.Down != nil {
		defer a.mu.Unlock()
		return nil, a.Down
	}
	var out []identity.User
	for _, id := range ids {
		if u, ok := a.users[id]; ok {
			out = append(out, u)
		}
	}
	read := a.Read
	a.Read = nil
	a.mu.Unlock()
	if read != nil {
		read()
	}
	return out, nil
}

// ComplianceIDs implements holds.Accounts.
func (a *Accounts) ComplianceIDs(context.Context) ([]uuid.UUID, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []uuid.UUID
	for id, u := range a.users {
		if u.Role == identity.RoleCompliance {
			out = append(out, id)
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return out, nil
}

// Log is the audit log's About on a recorder: the entries whose target
// or actor names the id, newest first, each with its index as its id.
// Prune hides the entries recorded so far, as the audit log's retention
// removes old ones.
type Log struct {
	R      *audittest.Recorder
	mu     sync.Mutex
	pruned int
}

// Prune removes every entry recorded so far from what About reads.
func (l *Log) Prune() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pruned = len(l.R.Entries())
}

// About implements members.AuditLog.
func (l *Log) About(_ context.Context, id uuid.UUID) (iter.Seq2[audit.Event, error], error) {
	l.mu.Lock()
	from := l.pruned
	l.mu.Unlock()
	entries := l.R.Entries()
	return func(yield func(audit.Event, error) bool) {
		for i := len(entries) - 1; i >= from; i-- {
			e := entries[i]
			if e.Actor == id || strings.Contains(e.Target, id.String()) {
				ev := audit.Event{
					ID: strconv.Itoa(i), At: time.Unix(int64(i), 0).UTC(),
					Actor: e.Actor, Action: e.Action, Target: e.Target, Outcome: e.Outcome, Details: e.Details,
				}
				if !yield(ev, nil) {
					return
				}
			}
		}
	}, nil
}
