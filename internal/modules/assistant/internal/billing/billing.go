// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package billing decides who pays an assistant's call, and keeps the
// provider keys, the limits and the usage that go with it (docs/explanation/assistants.md#who-pays,
// docs/explanation/assistants.md). The answerer asks it through the port
// assistant.Billing; people manage keys and limits through Service.
package billing

import (
	"fmt"
	"math"
	"strconv"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Policy is the organization's ai_billing setting: which keys pay the
// channel side and the personal side.
type Policy string

// The policies.
const (
	// PolicyOrganization: the organization's key pays both sides.
	PolicyOrganization Policy = "organization"
	// PolicyChannelAndUser: the channel's key pays the channel side, the
	// person's key the personal side.
	PolicyChannelAndUser Policy = "channel_and_user"
	// PolicyMixed: the channel's key, else the organization's, pays the
	// channel side; the person's key the personal side.
	PolicyMixed Policy = "mixed"
)

// Valid reports whether p is one of the policies.
func (p Policy) Valid() bool {
	return p == PolicyOrganization || p == PolicyChannelAndUser || p == PolicyMixed
}

// Micros are millionths of a US dollar, the unit spend and limits are
// counted in.
type Micros int64

// maxUSD bounds a limit: far above any monthly budget, far below what
// Micros holds.
const maxUSD = 1_000_000

// FromUSD converts a limit in US dollars.
func FromUSD(usd float64) (Micros, error) {
	if math.IsNaN(usd) || usd < 0 || usd > maxUSD {
		return 0, fmt.Errorf("%w: a limit is 0 to %d US dollars", assistant.ErrInvalidInput, maxUSD)
	}
	return Micros(math.Round(usd * 1e6)), nil
}

// USD is m in US dollars.
func (m Micros) USD() float64 { return float64(m) / 1e6 }

// Text is the amount in US dollars as audit entries name it, exactly.
func (m Micros) Text() string { return strconv.FormatFloat(m.USD(), 'f', -1, 64) }

// Key is a provider key of the organization, a channel or a person, as
// the API shows it: never the key itself, only its last four characters.
type Key struct {
	ID    uuid.UUID
	Scope runs.KeyScope
	// OwnerID is the channel or the person; zero for the organization.
	OwnerID  uuid.UUID
	Provider string
	Last4    string
	// MonthlyLimit bounds what the key pays in a calendar month (UTC);
	// nil for no limit.
	MonthlyLimit *Micros
	// PersonLimit is, on an organization key, what each person may spend
	// on it in a month unless an admin set their own; nil for no limit.
	PersonLimit *Micros
	CreatedBy   uuid.UUID
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Call is what ResolvePayer decides on: the policy, what triggered the
// call, where and for whom, and the provider of the assistant's model.
type Call struct {
	Policy  Policy
	Trigger runs.Trigger
	// Direct says the conversation is a direct one: it has no channel keys.
	Direct    bool
	ChannelID uuid.UUID
	PersonID  uuid.UUID
	Provider  string
	// Organization: the organization pays (Bill.Organization).
	Organization bool
	// Personal: the personal side pays (Bill.Personal).
	Personal bool
}

// owner is a holder of keys.
type owner struct {
	scope runs.KeyScope
	id    uuid.UUID
}

// ResolvePayer is the only place that decides which key pays a call
// (docs/explanation/assistants.md#who-pays). Of the owners the policy names for the trigger's side, in
// order, the first holding a key of the call's provider pays. When none
// does, the problem says why: those owners hold keys of other providers
// only (wrongProvider), or no key at all, named by the first owner.
// keys are the keys the owners hold; others are ignored.
func ResolvePayer(c Call, keys []Key) (Key, chat.AnswerProblem) {
	owners := payers(c)
	held := false
	for _, o := range owners {
		for _, k := range keys {
			if k.Scope != o.scope || k.OwnerID != o.id {
				continue
			}
			if k.Provider == c.Provider {
				return k, ""
			}
			held = true
		}
	}
	if held {
		return Key{}, chat.ProblemWrongProvider
	}
	return Key{}, missing[owners[0].scope]
}

// SideOf is the side that pays c: the trigger's, except that under
// channel_and_user a direct conversation of several people, which holds
// no channel key, pays on the personal side as a direct question does,
// the evaluation of an organization's assistant is the organization's,
// and a person's own workflow's step the person's.
func SideOf(c Call) runs.Payer {
	if c.Organization {
		return runs.PayerOrganization
	}
	if c.Personal {
		return runs.PayerPersonal
	}
	if c.Policy == PolicyChannelAndUser && c.Direct {
		return runs.PayerPersonal
	}
	return runs.PayerOf(c.Trigger)
}

// payers are the owners whose keys may pay c, in order.
func payers(c Call) []owner {
	org := owner{scope: runs.ScopeOrganization}
	personal := SideOf(c) == runs.PayerPersonal
	switch {
	case c.Organization:
		return []owner{org}
	case c.Policy == PolicyChannelAndUser && !personal:
		return []owner{{runs.ScopeChannel, c.ChannelID}}
	case c.Policy == PolicyMixed && !personal:
		return []owner{{runs.ScopeChannel, c.ChannelID}, org}
	case c.Policy == PolicyOrganization:
		return []owner{org}
	default:
		return []owner{{runs.ScopePerson, c.PersonID}}
	}
}

var missing = map[runs.KeyScope]chat.AnswerProblem{
	runs.ScopeOrganization: chat.ProblemNoOrganizationKey,
	runs.ScopeChannel:      chat.ProblemNoChannelKey,
	runs.ScopePerson:       chat.ProblemNoPersonalKey,
}

var limitReached = map[runs.KeyScope]chat.AnswerProblem{
	runs.ScopeOrganization: chat.ProblemOrganizationLimit,
	runs.ScopeChannel:      chat.ProblemChannelLimit,
	runs.ScopePerson:       chat.ProblemPersonalLimit,
}

// monthOf is the calendar month in UTC that t falls in, as its first
// instant and the first of the next.
func monthOf(t time.Time) (from, to time.Time) {
	t = t.UTC()
	from = time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
	return from, from.AddDate(0, 1, 0)
}
