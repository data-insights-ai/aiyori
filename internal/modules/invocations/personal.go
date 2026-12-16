// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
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

// ofOwnedAgents are the invocations of the person's agents as their owner
// may see them (ADR 0040, "The invocation log"): who else asked is
// someone else's data, so it shows as Nobody, and where the owner is no
// member, the conversation, message and reply stay unnamed too. Without
// the Members port it names none.
func (s *Service) ofOwnedAgents(ctx context.Context, person uuid.UUID) ([]Invocation, error) {
	agents, err := s.p.Owners.AgentsOwnedBy(ctx, person)
	if err != nil || len(agents) == 0 {
		return []Invocation{}, err
	}
	all, err := s.p.Store.InvocationsOf(ctx, agents)
	if err != nil {
		return nil, err
	}
	reads := map[uuid.UUID]bool{}
	for i, inv := range all {
		if inv.AskerID != person {
			all[i].AskerID = Nobody
		}
		in, asked := reads[inv.ChannelID]
		if !asked && s.p.Members != nil {
			members, err := s.p.Members.MembersAmong(ctx, inv.ChannelID, []uuid.UUID{person})
			if err != nil {
				return nil, err
			}
			in = len(members) > 0
			reads[inv.ChannelID] = in
		}
		if !in {
			all[i].ChannelID, all[i].MessageID, all[i].ReplyID = uuid.UUID{}, uuid.UUID{}, uuid.UUID{}
		}
	}
	return all, nil
}

// ErasePerson removes the person from the module in one transaction under
// the holds' lock: their notices go and their opt-ins name nobody; their
// invocations, policies and switches name nobody and their yeses go, but
// where a hold keeps them (a held conversation, or a hold naming them as
// custodian) they stay as they were, a yes marked erased so it no longer
// counts. It may run again. Their agents' invocations follow the agent,
// which identity hands on. The handles of the calls they asked end first,
// while those calls still name them. It checks no caller.
func (s *Service) ErasePerson(ctx context.Context, person uuid.UUID) error {
	if _, err := s.End(ctx, HandleEvent{Reason: EndAskerErased, Asker: person}); err != nil {
		return err
	}
	return s.underHolds(ctx, func(ctx context.Context, tx Store, held records.HeldScope) error {
		if err := s.forgetUnheld(ctx, tx, []uuid.UUID{person}, held); err != nil {
			return err
		}
		if err := tx.DeleteNotices(ctx, person); err != nil {
			return fmt.Errorf("notices: %w", err)
		}
		if err := tx.ForgetOptIns(ctx, person); err != nil {
			return fmt.Errorf("envelope opt-ins: %w", err)
		}
		return nil
	})
}

// forgetUnheld forgets of people what no hold in held keeps: their
// invocations, policies and switches name nobody, their yeses go, and a
// yes a hold keeps is marked erased. It runs for an erasure and again,
// once a hold is released, for the people erased meanwhile (ForgetErased).
func (s *Service) forgetUnheld(ctx context.Context, tx Store, people []uuid.UUID, held records.HeldScope) error {
	steps := []struct {
		what string
		run  func() error
	}{
		{"invocations", func() error { return tx.ForgetAskers(ctx, people, held) }},
		{"consents", func() error { return tx.EraseConsents(ctx, people, held, s.p.Now()) }},
		{"policies", func() error { return tx.ForgetPolicySetters(ctx, people, held) }},
		{"switches", func() error { return tx.ForgetSwitchers(ctx, people, held) }},
	}
	for _, step := range steps {
		if err := step.run(); err != nil {
			return fmt.Errorf("%s: %w", step.what, err)
		}
	}
	return nil
}

// ForgetErased finishes the erasures a legal hold held back: once no hold
// keeps them, what the module kept of erased accounts goes as their
// erasure would have let it (forgetUnheld), a page of identity's erased
// accounts (identity.ErasedSweep) per transaction under the holds' lock.
// It checks no caller; compliance's retention does.
func (s *Service) ForgetErased(ctx context.Context) error {
	sweep := identity.ErasedSweep{Erasures: s.p.Erasures, Named: s.p.Store.NamedPeople, Demo: s.p.Demo, Page: s.p.ErasedPage}
	_, err := sweep.Forget(ctx, func(ctx context.Context, gone []uuid.UUID) (int, error) {
		return 0, s.underHolds(ctx, func(ctx context.Context, tx Store, held records.HeldScope) error {
			return s.forgetUnheld(ctx, tx, gone, held)
		})
	})
	return err
}

// sweepBatch bounds one transaction of the retention sweep, so it never
// holds the holds' lock for long.
const sweepBatch = 1000

// ForgetAskersBefore puts Nobody in place of the askers of the invocations
// created before before, but those a hold keeps, in batches; it says
// how many.
func (s *Service) ForgetAskersBefore(ctx context.Context, before time.Time) (int, error) {
	total := 0
	for {
		n := 0
		err := s.underHolds(ctx, func(ctx context.Context, tx Store, held records.HeldScope) error {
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
// reads what legal holds keep: conversations and custodians.
func (s *Service) underHolds(ctx context.Context, fn func(context.Context, Store, records.HeldScope) error) error {
	if s.p.Holds == nil {
		return ErrNoHolds
	}
	return s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := tx.LockHolds(ctx); err != nil {
			return err
		}
		held, err := s.p.Holds(ctx)
		if err != nil {
			return err
		}
		return fn(ctx, tx, held)
	})
}
