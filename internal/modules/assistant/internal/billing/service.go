// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package billing

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/embeddings"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Store keeps the policy, the keys sealed, the people's own limits, and
// reads the runs' spend and usage; internal/modules/assistant/internal/postgres
// implements it. A lookup that finds nothing returns
// assistant.ErrNotFound. A key's write stores its event (ai_key.updated)
// in its transaction.
type Store interface {
	// Policy is the stored policy, PolicyOrganization while none is.
	Policy(ctx context.Context) (Policy, error)
	SetPolicy(ctx context.Context, p Policy, by uuid.UUID, at time.Time, ch assistant.Event) error
	// SearchModel is the organization's embedding model, zero while the
	// workspace search is off.
	SearchModel(ctx context.Context) (embeddings.SearchModel, error)
	SetSearchModel(ctx context.Context, m embeddings.SearchModel, by uuid.UUID, at time.Time, ch assistant.Event) error
	// InsertKey stores k with its sealed secret; assistant.ErrConflict
	// when its owner holds a key of that provider already.
	InsertKey(ctx context.Context, k Key, sealed []byte, ev assistant.Event) error
	Key(ctx context.Context, id uuid.UUID) (Key, error)
	// Keys lists the keys of scope, of the owners named (every owner of
	// the scope for nil), oldest first.
	Keys(ctx context.Context, scope runs.KeyScope, owners []uuid.UUID) ([]Key, error)
	Sealed(ctx context.Context, id uuid.UUID) ([]byte, error)
	ReplaceSecret(ctx context.Context, id uuid.UUID, sealed []byte, last4 string, at time.Time, ev assistant.Event) error
	SetLimits(ctx context.Context, id uuid.UUID, monthly, person *Micros, at time.Time, ev assistant.Event) error
	DeleteKey(ctx context.Context, id uuid.UUID, ev assistant.Event) error
	PersonLimits(ctx context.Context) ([]PersonLimit, error)
	// PersonLimit is a person's own limit; nil when an admin set none.
	PersonLimit(ctx context.Context, userID uuid.UUID) (*Micros, error)
	SetPersonLimit(ctx context.Context, l PersonLimit, ch assistant.Event) error
	DeletePersonLimit(ctx context.Context, userID uuid.UUID, ch assistant.Event) error

	// Spent sums the runs a key paid that started in [from, to), only
	// those person asked for when person is not nil.
	Spent(ctx context.Context, keyID uuid.UUID, person *uuid.UUID, from, to time.Time) (Micros, error)
	Usage(ctx context.Context, q UsageQuery) ([]UsageRow, error)
	// BusiestRequesters are the people who started the most runs since,
	// as the runs' limit per person counts them, most first, at most n.
	BusiestRequesters(ctx context.Context, since time.Time, n int) ([]Requested, error)
}

// Fallback is the configured organization key (AI_ORGANIZATION_KEY of
// AI_PROVIDER): it pays as the organization's key of its provider while
// the store holds none, so test hosts answer before an admin enters keys
// (docs/explanation/assistants.md#who-pays). The people's limits hold on it; it has a monthly limit only
// on a demo instance (DEMO_AI_LIMIT), where anyone may spend it.
type Fallback struct {
	Provider string
	Secret   runs.Secret
	// MonthlyLimit bounds its spend a month; nil for none.
	MonthlyLimit *Micros
}

// Service is the billing of assistants' calls.
type Service struct {
	store       Store
	spend       Spend
	sealer      Sealer
	channels    Channels
	pauses      Pauses
	vectors     Embeddings
	admins      Admins
	models      assistant.Models
	audit       Audit
	fallback    *Fallback
	announced   Announced
	logger      *slog.Logger
	now         func() time.Time
	demo        bool
	runsPerHour int
}

// Ports are what a Service works on.
type Ports struct {
	Store    Store
	Spend    Spend
	Sealer   Sealer
	Channels Channels
	// Pauses ends pauses for billing; nil ends none.
	Pauses Pauses
	// Embeddings drops the vectors when the search model changes; nil
	// drops none (the work role, which changes no model).
	Embeddings Embeddings
	// Admins hear of the organization's and channels' keys' changes; nil
	// tells none, as in the work role, which changes no key.
	Admins Admins
	// Models tells the providers keys may be for.
	Models assistant.Models
	// Audit records changes; nil records nothing.
	Audit Audit
	// Fallback is the configured key, in the role that pays with it (work);
	// nil for none.
	Fallback *Fallback
	// Announced tells a role without the key (serve) of the work role's
	// fallback key; nil when Fallback is set or there is none.
	Announced Announced
	// Logger logs spend that could not be counted; nil discards it.
	Logger *slog.Logger
	// Now is the clock, time.Now when nil.
	Now  func() time.Time
	Demo bool // DEMO_MODE: no channel's key, as a visitor's channel goes
	// RunsPerHour is AI_RUNS_PER_PERSON_PER_HOUR, which RunUse names.
	RunsPerHour int
}

// NewService returns the billing on its ports.
func NewService(p Ports) *Service {
	s := &Service{
		store: p.Store, spend: p.Spend, sealer: p.Sealer, channels: p.Channels, pauses: p.Pauses,
		vectors: p.Embeddings, admins: p.Admins, models: p.Models, audit: p.Audit,
		fallback: p.Fallback, announced: p.Announced, logger: p.Logger, now: p.Now, demo: p.Demo, runsPerHour: p.RunsPerHour,
	}
	if s.audit == nil {
		s.audit = noAudit{}
	}
	if s.logger == nil {
		s.logger = slog.New(slog.DiscardHandler)
	}
	if s.now == nil {
		s.now = time.Now
	}
	return s
}

type noAudit struct{}

func (noAudit) Record(context.Context, audit.Entry) {}

// Charge implements assistant.Billing: Check's key, and its secret.
func (s *Service) Charge(ctx context.Context, b runs.Bill) (runs.Charge, chat.AnswerProblem, error) {
	key, charge, problem, err := s.check(ctx, b)
	if err != nil || problem != "" {
		return charge, problem, err
	}
	charge.Secret, err = s.secret(ctx, key)
	if err != nil {
		return runs.Charge{}, "", err
	}
	return charge, "", nil
}

// Check implements assistant.Checker: the key ResolvePayer names, if its
// limits and the person's leave room, without opening it. A role without
// the fallback key (serve) counts the one the work role announced.
func (s *Service) Check(ctx context.Context, b runs.Bill) (runs.Charge, chat.AnswerProblem, error) {
	_, charge, problem, err := s.check(ctx, b)
	return charge, problem, err
}

// check is Check with the key it names.
func (s *Service) check(ctx context.Context, b runs.Bill) (Key, runs.Charge, chat.AnswerProblem, error) {
	policy, err := s.store.Policy(ctx)
	if err != nil {
		return Key{}, runs.Charge{}, "", err
	}
	call := Call{
		Policy: policy, Trigger: b.Trigger, Direct: b.Direct, ChannelID: b.ChannelID, PersonID: b.PersonID, Provider: b.Provider, Organization: b.Organization,
		Personal: b.Personal,
	}
	keys, err := s.candidates(ctx, call)
	if err != nil {
		return Key{}, runs.Charge{}, "", err
	}
	// A refusal still names the side, which the run records.
	side := runs.Charge{Payer: SideOf(call)}
	key, problem := ResolvePayer(call, keys)
	if problem != "" {
		return Key{}, side, problem, nil
	}
	problem, err = s.withinLimits(ctx, key, b)
	switch {
	case err != nil:
		return Key{}, runs.Charge{}, "", err
	case problem != "":
		return Key{}, side, problem, nil
	}
	return key, runs.Charge{Payer: SideOf(call), KeyID: key.ID, KeyScope: key.Scope, PersonID: b.PersonID, At: b.At}, "", nil
}

// candidates are the keys of the owners the policy may name for c, with
// the fallback as the organization's when it holds none of its provider.
func (s *Service) candidates(ctx context.Context, c Call) ([]Key, error) {
	var out []Key
	for _, o := range payers(c) {
		var owners []uuid.UUID
		if o.scope != runs.ScopeOrganization {
			owners = []uuid.UUID{o.id}
		}
		keys, err := s.store.Keys(ctx, o.scope, owners)
		if err != nil {
			return nil, err
		}
		if o.scope == runs.ScopeOrganization {
			keys = withFallback(keys, s.fallbackProvider(ctx), s.fallbackLimit())
		}
		out = append(out, keys...)
	}
	return out, nil
}

func withFallback(org []Key, provider string, limit *Micros) []Key {
	if provider == "" {
		return org
	}
	for _, k := range org {
		if k.Provider == provider {
			return org
		}
	}
	return append(org, Key{Scope: runs.ScopeOrganization, Provider: provider, MonthlyLimit: limit})
}

// fallbackLimit is the configured fallback's monthly limit, where it pays.
func (s *Service) fallbackLimit() *Micros {
	if s.fallback == nil {
		return nil
	}
	return s.fallback.MonthlyLimit
}

// withinLimits checks the key's spend this month against its limit and,
// on an organization key, the person's against theirs. A model without
// a price is refused while either applies, since its spend would not
// count.
func (s *Service) withinLimits(ctx context.Context, k Key, b runs.Bill) (chat.AnswerProblem, error) {
	personLimit, err := s.personLimitOn(ctx, k, b.PersonID)
	if err != nil {
		return "", err
	}
	if k.MonthlyLimit == nil && personLimit == nil {
		return "", nil
	}
	if !b.Priced {
		return chat.ProblemUnpriced, nil
	}
	from, to := monthOf(b.At)
	if k.MonthlyLimit != nil {
		spent, err := s.spent(ctx, k.ID, nil, from, to)
		if err != nil {
			return "", err
		}
		if spent >= *k.MonthlyLimit {
			return limitReached[k.Scope], nil
		}
	}
	if personLimit != nil {
		spent, err := s.spent(ctx, k.ID, &b.PersonID, from, to)
		if err != nil {
			return "", err
		}
		if spent >= *personLimit {
			return chat.ProblemPersonLimit, nil
		}
	}
	return "", nil
}

// personLimitOn is the limit of a person on an organization key, the
// fallback key included: the one an admin set for them, else the key's
// default (the fallback has none); nil on other keys.
func (s *Service) personLimitOn(ctx context.Context, k Key, person uuid.UUID) (*Micros, error) {
	if k.Scope != runs.ScopeOrganization {
		return nil, nil
	}
	own, err := s.store.PersonLimit(ctx, person)
	if err != nil || own != nil {
		return own, err
	}
	return k.PersonLimit, nil
}

func (s *Service) spent(ctx context.Context, keyID uuid.UUID, person *uuid.UUID, from, to time.Time) (Micros, error) {
	return s.spend.Spent(ctx, account(keyID, person, from), func(ctx context.Context) (Micros, error) {
		return s.store.Spent(ctx, keyID, person, from, to)
	})
}

// account names a spend: the month, the key (the nil id for the fallback)
// and, for a person's spend on it, the person.
func account(keyID uuid.UUID, person *uuid.UUID, month time.Time) string {
	name := month.Format("2006-01") + ":" + keyID.String()
	if person != nil {
		name += ":" + person.String()
	}
	return name
}

// secret opens the key's secret, or the fallback's.
func (s *Service) secret(ctx context.Context, k Key) (runs.Secret, error) {
	if k.ID == uuid.Nil() {
		if s.fallback == nil {
			return "", errNoFallback
		}
		return s.fallback.Secret, nil
	}
	sealed, err := s.store.Sealed(ctx, k.ID)
	if err != nil {
		return "", err
	}
	plain, err := s.sealer.Open(ctx, sealed, binding(k)...)
	if err != nil {
		return "", fmt.Errorf("open key %s: %w", k.ID, err)
	}
	return runs.Secret(plain), nil
}

// errNoFallback: the configured key was named where it is not, in serve,
// which only checks a call and never makes one.
var errNoFallback = errors.New("billing: the fallback key is only in the work role")

// binding ties a sealed secret to its record, so one copied to another
// key, owner or provider does not open.
func binding(k Key) []string {
	return []string{k.ID.String(), string(k.Scope), k.OwnerID.String(), k.Provider}
}

// Settle implements assistant.Billing.
func (s *Service) Settle(ctx context.Context, c runs.Charge, costUSD float64) {
	if c.KeyScope == "" || costUSD <= 0 {
		return
	}
	cost := Micros(costUSD*1e6 + 0.5)
	from, _ := monthOf(c.At)
	accounts := []string{account(c.KeyID, nil, from)}
	if c.KeyScope == runs.ScopeOrganization {
		accounts = append(accounts, account(c.KeyID, &c.PersonID, from))
	}
	for _, a := range accounts {
		if err := s.spend.Add(ctx, a, cost); err != nil {
			// The run holds the cost; the spend is summed from the runs again
			// once the kept one expires.
			s.logger.WarnContext(ctx, "assistant spend not counted", slog.String("key", c.KeyID.String()), slog.Any("error", err))
		}
	}
}

// lift ends the pauses for billing that a change of a key of scope and
// owner, of a person's limit (observer), or of the policy (all zero) could
// pay for: an organization key or the policy any channel's, a channel key
// its channel's, a person's limit that observer's. A personal key pays for
// no observer. It runs after the change is stored and only logs a failure:
// the change holds, and the pause ends on its own.
func (s *Service) lift(ctx context.Context, scope runs.KeyScope, owner, observer uuid.UUID) {
	if s.pauses == nil || scope == runs.ScopePerson {
		return
	}
	var channel uuid.UUID
	if scope == runs.ScopeChannel {
		channel = owner
	}
	if err := s.pauses.LiftBillingPauses(ctx, channel, observer); err != nil {
		s.logger.WarnContext(ctx, "end the observers' pauses for billing", slog.Any("error", err))
	}
}
