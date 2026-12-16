// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations

import (
	"context"
	"fmt"
	"time"
	"uuid"
)

// Personal is what the module keeps of one person (ADR 0040, "The
// invocation log"): the invocations they asked for, those of the agents
// they own with other askers left out, their yeses, the policies they set,
// the switches they turned off, the notices they were shown and their
// envelope opt-ins.
type Personal struct {
	Asked     []Invocation
	OfAgents  []Invocation
	Consents  []Consent
	Policies  []Policy
	Switches  []Switch
	Notices   []Notice
	Envelopes []Envelope
}

// PersonalData reads the person's part for their export. It checks no
// caller; compliance's export does.
func (s *Service) PersonalData(ctx context.Context, person uuid.UUID) (Personal, error) {
	var out Personal
	var err error
	st := s.p.Store
	if out.Asked, err = st.AskedBy(ctx, person); err != nil {
		return Personal{}, err
	}
	if out.OfAgents, err = s.ofOwnedAgents(ctx, person); err != nil {
		return Personal{}, err
	}
	if out.Consents, err = st.ConsentsOf(ctx, person); err != nil {
		return Personal{}, err
	}
	if out.Policies, err = st.PoliciesSetBy(ctx, person); err != nil {
		return Personal{}, err
	}
	if out.Switches, err = st.SwitchesOffBy(ctx, person); err != nil {
		return Personal{}, err
	}
	if out.Notices, err = st.NoticesOf(ctx, person); err != nil {
		return Personal{}, err
	}
	out.Envelopes, err = st.EnvelopesOptedInBy(ctx, person)
	return out, err
}

// ofOwnedAgents are the invocations of the person's agents; who else
// asked is someone else's data, so it shows as Nobody.
func (s *Service) ofOwnedAgents(ctx context.Context, person uuid.UUID) ([]Invocation, error) {
	agents, err := s.p.Owners.AgentsOwnedBy(ctx, person)
	if err != nil || len(agents) == 0 {
		return []Invocation{}, err
	}
	all, err := s.p.Store.InvocationsOf(ctx, agents)
	for i := range all {
		if all[i].AskerID != person {
			all[i].AskerID = Nobody
		}
	}
	return all, err
}

// ErasePerson removes the person from the module in one transaction under
// the holds' lock: their notices go and their opt-ins name nobody; outside
// held conversations their invocations, policies and switches name nobody
// and their yeses go, while a held conversation keeps them as they were,
// a yes marked erased so it no longer counts. It may run again. Their
// agents' invocations follow the agent, which identity hands on. It checks
// no caller.
func (s *Service) ErasePerson(ctx context.Context, person uuid.UUID) error {
	return s.underHolds(ctx, func(ctx context.Context, tx Store, held []uuid.UUID) error {
		steps := []struct {
			what string
			run  func() error
		}{
			{"invocations", func() error { return tx.ForgetAsker(ctx, person, held) }},
			{"consents", func() error { return tx.EraseConsents(ctx, person, held, s.p.Now()) }},
			{"policies", func() error { return tx.ForgetPolicySetter(ctx, person, held) }},
			{"switches", func() error { return tx.ForgetSwitcher(ctx, person, held) }},
			{"notices", func() error { return tx.DeleteNotices(ctx, person) }},
			{"envelope opt-ins", func() error { return tx.ForgetOptIns(ctx, person) }},
		}
		for _, step := range steps {
			if err := step.run(); err != nil {
				return fmt.Errorf("%s: %w", step.what, err)
			}
		}
		return nil
	})
}

// sweepBatch bounds one transaction of the retention sweep, so it never
// holds the holds' lock for long.
const sweepBatch = 1000

// ForgetAskersBefore puts Nobody in place of the askers of the invocations
// created before before, outside held conversations, in batches; it says
// how many.
func (s *Service) ForgetAskersBefore(ctx context.Context, before time.Time) (int, error) {
	total := 0
	for {
		n := 0
		err := s.underHolds(ctx, func(ctx context.Context, tx Store, held []uuid.UUID) error {
			var err error
			n, err = tx.ForgetAskersBefore(ctx, before, held, sweepBatch)
			return err
		})
		total += n
		if err != nil || n < sweepBatch {
			return total, err
		}
	}
}

// underHolds runs fn in a transaction that holds chat.HoldsLock shared and
// names the conversations legal holds keep.
func (s *Service) underHolds(ctx context.Context, fn func(context.Context, Store, []uuid.UUID) error) error {
	if s.p.Holds == nil {
		return ErrNoHolds
	}
	return s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := tx.LockHolds(ctx); err != nil {
			return err
		}
		held, err := s.p.Holds.HeldConversations(ctx)
		if err != nil {
			return err
		}
		if held == nil {
			held = []uuid.UUID{}
		}
		return fn(ctx, tx, held)
	})
}
