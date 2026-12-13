// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package switches

import (
	"context"
	"encoding/json/v2"
	"strconv"
	"time"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// Changed is the realtime event of a switch an admin set, told to every
// admin (identity.AdminsTopic), whose open page refetches the switches.
const Changed = "switches.changed"

// State is a switch as admins read it.
type State struct {
	Name string
	// Module is the module of a part's switch; empty for a module's.
	Module string
	// On is what an admin set; Forced says SWITCHED_OFF holds it off on
	// the process that answered.
	On, Forced bool
	// ChangedAt is when an admin last set it; zero while none did.
	ChangedAt time.Time
}

// Auditor records an admin's change (audit.Service).
type Auditor interface {
	Record(ctx context.Context, e audit.Entry)
}

// Service lists and sets the switches, for admins.
type Service struct {
	set    *Set
	audits Auditor
	events *outbox.Writer
	now    func() time.Time
}

// NewService sets the switches of set, auditing with audits and telling the
// admins through events.
func NewService(set *Set, audits Auditor, events *outbox.Writer) *Service {
	return &Service{set: set, audits: audits, events: events, now: time.Now}
}

// List is every switch, in the modules' order.
func (s *Service) List(ctx context.Context) ([]State, error) {
	if _, err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	rows, err := stored(ctx, s.set.pool)
	if err != nil {
		return nil, err
	}
	out := make([]State, len(s.set.known))
	for i, name := range s.set.known {
		out[i] = s.state(name, rows)
	}
	return out, nil
}

// Switch sets name on or off for every process. The change, its audit
// entry and the admins' event commit together; each process reads it
// once it committed (Set.Listen), this one at once.
func (s *Service) Switch(ctx context.Context, name string, on bool) (State, error) {
	p, err := requireAdmin(ctx)
	if err != nil {
		return State{}, err
	}
	if err := s.set.check(name); err != nil {
		return State{}, err
	}
	err = s.set.pool.InTx(ctx, func(ctx context.Context) error {
		if err := put(ctx, s.set.pool, name, on, s.now()); err != nil {
			return err
		}
		payload, err := json.Marshal(map[string]string{"type": Changed})
		if err != nil {
			return err
		}
		if err := s.events.Write(ctx, outbox.Live(identity.AdminsTopic, Changed, payload)); err != nil {
			return err
		}
		// The transaction's last statement: a failed append rolls the change back.
		s.audits.Record(ctx, audit.Entry{
			Action: audit.SwitchChanged, Target: "switches/" + name, Actor: p.UserID, KeyID: p.KeyID,
			Details: map[string]string{"on": strconv.FormatBool(on)},
		})
		return nil
	})
	if err != nil {
		return State{}, err
	}
	if err := s.set.Reload(ctx); err != nil {
		return State{}, err
	}
	rows, err := stored(ctx, s.set.pool)
	if err != nil {
		return State{}, err
	}
	return s.state(name, rows), nil
}

func (s *Service) state(name string, rows map[string]row) State {
	st := State{Name: name, On: true, Forced: s.set.forced[name]}
	if m := moduleOf(name); m != name {
		st.Module = m
	}
	if r, ok := rows[name]; ok {
		st.On, st.ChangedAt = r.on, r.changedAt
	}
	return st
}

// requireAdmin is the caller, when it acts as an admin.
func requireAdmin(ctx context.Context) (identity.Principal, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.Principal{}, err
	}
	if !p.ActsAsAdmin() {
		return identity.Principal{}, identity.ErrForbidden
	}
	return p, nil
}
