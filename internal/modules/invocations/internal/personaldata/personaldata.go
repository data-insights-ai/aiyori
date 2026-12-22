// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package personaldata is what the invocations module keeps of one person
// (ADR 0016, ADR 0040 "The invocation log"): its read for the export,
// the erasure, and the retention sweep of the askers, each under the
// legal holds (docs/explanation/legal-holds.md). The export's format is internal/personal's.
package personaldata

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/calllog"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/handles"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/notices"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/rules"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/runtime"
)

// ErrNoHolds: the service was built without the Holds port, so it
// cannot tell what a legal hold keeps and removes nothing.
var ErrNoHolds = errors.New("invocations: no Holds port")

// Personal is what the module keeps of one person: the invocations they
// asked for, those of the agents they own with other askers left out,
// their yeses, the policies they set, the switches they turned off, the
// notices they were shown and their envelope opt-ins.
type Personal struct {
	Asked     []calllog.Invocation
	OfAgents  []calllog.Invocation
	Consents  []rules.Consent
	Policies  []rules.Policy
	Switches  []rules.Switch
	Notices   []notices.Notice
	Envelopes []runtime.Envelope
}

// Store reads and forgets the person columns.
type Store interface {
	// LockHolds takes chat.HoldsLock shared until the transaction ends,
	// so a hold committed before is seen and one after waits.
	LockHolds(ctx context.Context) error

	// AskedBy lists the person's invocations, oldest first.
	AskedBy(ctx context.Context, person uuid.UUID) ([]calllog.Invocation, error)
	// InvocationsOf lists the agents' invocations, oldest first.
	InvocationsOf(ctx context.Context, agents []uuid.UUID) ([]calllog.Invocation, error)
	ConsentsOf(ctx context.Context, person uuid.UUID) ([]rules.Consent, error)
	PoliciesSetBy(ctx context.Context, person uuid.UUID) ([]rules.Policy, error)
	SwitchesOffBy(ctx context.Context, person uuid.UUID) ([]rules.Switch, error)
	NoticesOf(ctx context.Context, person uuid.UUID) ([]notices.Notice, error)
	EnvelopesOptedInBy(ctx context.Context, person uuid.UUID) ([]runtime.Envelope, error)

	// ForgetAskers, ForgetPolicySetters and ForgetSwitchers put Nobody in
	// place of the people, except where held keeps them: a held
	// conversation, or anywhere for a custodian.
	ForgetAskers(ctx context.Context, people []uuid.UUID, held records.HeldScope) error
	ForgetPolicySetters(ctx context.Context, people []uuid.UUID, held records.HeldScope) error
	ForgetSwitchers(ctx context.Context, people []uuid.UUID, held records.HeldScope) error
	// EraseConsents deletes the people's yeses, except where held keeps
	// them, which it marks erased at at unless they are already.
	EraseConsents(ctx context.Context, people []uuid.UUID, held records.HeldScope, at time.Time) error
	// NamedPeople lists, by id after the cursor, the people the columns
	// above still name, for a demo instance's sweep (identity.ErasedSweep).
	NamedPeople(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error)
	// ForgetOptIns puts Nobody in place of the person who opted in; the
	// opt-in stays the agent's.
	ForgetOptIns(ctx context.Context, person uuid.UUID) error
	DeleteNotices(ctx context.Context, person uuid.UUID) error
	// ForgetAskersBefore puts Nobody in place of the askers of at most
	// limit invocations created before before, but those held keeps, and
	// says how many.
	ForgetAskersBefore(ctx context.Context, before time.Time, held records.HeldScope, limit int) (int, error)
}

// Holds reads what legal holds keep by conversation and person (chat's
// records.Service.HeldScope): a held conversation and a custodian keep
// what the module records there for the hold (docs/explanation/legal-holds.md). The caller
// holds Store.LockHolds in the transaction it reads them in.
type Holds func(ctx context.Context) (records.HeldScope, error)

// Owners names the agents a person owns, whose invocations their export
// holds.
type Owners interface {
	AgentsOwnedBy(ctx context.Context, person uuid.UUID) ([]uuid.UUID, error)
}

// Ports are what the person's data needs.
type Ports struct {
	Store Store
	// InTx runs fn in one transaction, on the store of that transaction.
	InTx   func(ctx context.Context, fn func(context.Context, Store) error) error
	Holds  Holds
	Owners Owners
	// AsOwnerSees is the log as the person who owns their agents may see
	// it (calllog.Service.AsOwnerSees).
	AsOwnerSees func(ctx context.Context, person uuid.UUID, all []calllog.Invocation) ([]calllog.Invocation, error)
	// End ends the handles an event scopes and closes their calls
	// (revoke.Service.Revoke).
	End func(ctx context.Context, e handles.Event) (int, error)
	// Erasures, Demo and ErasedPage are the sweep's of identity's erased
	// accounts (identity.ErasedSweep).
	Erasures   identity.Erasures
	Demo       bool
	ErasedPage int
	Now        func() time.Time
}

// Service reads, erases and forgets the person columns.
type Service struct {
	p Ports
}

// New returns the person's data on p.
func New(p Ports) *Service { return &Service{p: p} }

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
// may see them (AsOwnerSees): only those in conversations they are a
// member of, another asker shown as Nobody.
func (s *Service) ofOwnedAgents(ctx context.Context, person uuid.UUID) ([]calllog.Invocation, error) {
	agents, err := s.p.Owners.AgentsOwnedBy(ctx, person)
	if err != nil || len(agents) == 0 {
		return []calllog.Invocation{}, err
	}
	all, err := s.p.Store.InvocationsOf(ctx, agents)
	if err != nil {
		return nil, err
	}
	return s.p.AsOwnerSees(ctx, person, all)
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
	if _, err := s.p.End(ctx, handles.Event{Reason: handles.AskerErased, Asker: person}); err != nil {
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
	return s.p.InTx(ctx, func(ctx context.Context, tx Store) error {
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
