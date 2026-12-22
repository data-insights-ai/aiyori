// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"cmp"
	"context"
	"log/slog"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
)

// Billing decides which key pays a call and keeps the spend its limits
// are checked on (docs/explanation/assistants.md#who-pays); internal/modules/assistant/internal/billing answers it.
type Billing interface {
	// Charge resolves the key that pays b and checks its limits. A refusal
	// is the problem the answer closes with, before any model is called,
	// and its Charge names only the side that would have paid; err is the
	// infrastructure's.
	Charge(ctx context.Context, b Bill) (Charge, chat.AnswerProblem, error)
	// Settle adds what the call cost to the spend of c's key. The run
	// records the cost too, so a spend that cannot be added is counted
	// again from the runs; Settle logs that and never fails the answer.
	Settle(ctx context.Context, c Charge, costUSD float64)
	// KeyedProviders are the providers some key is in place for that the
	// policy lets pay for the caller's assistants: the organization's, a
	// channel's the caller can read, or the caller's own.
	KeyedProviders(ctx context.Context) (map[string]bool, error)
}

// Checker is what serve needs of billing for a slash command: whether a
// key will pay and its limits leave room, without opening the key, which
// only the work role does (docs/adr/0013-egress.md).
type Checker interface {
	Check(ctx context.Context, b Bill) (Charge, chat.AnswerProblem, error)
}

// Bill is a call to be paid.
type Bill struct {
	Trigger   Trigger
	ChannelID uuid.UUID
	// Direct says the conversation is a direct one, of any size.
	Direct bool
	// PersonID is who asked.
	PersonID uuid.UUID
	// Organization says the organization pays, whatever the policy: the
	// evaluation of one of its assistants.
	Organization bool
	// Personal says the personal side pays, whatever the trigger: a person's
	// own workflow's step (docs/explanation/workflows.md, "Billing").
	Personal bool
	Provider string
	// Priced says rho-llm knows the model's price, so what it costs counts
	// against a limit.
	Priced bool
	// At is when the run started; its month is the one it is paid in.
	At time.Time
}

// Charge is the key a call is paid with and the secret to call with.
type Charge struct {
	// Payer is the side that pays (docs/explanation/assistants.md#who-pays): the trigger's, or the
	// personal one for a group conversation under channel_and_user.
	Payer Payer
	// KeyID is the key that pays; zero for the configured fallback key.
	KeyID    uuid.UUID
	KeyScope KeyScope
	PersonID uuid.UUID
	At       time.Time
	Secret   Secret
}

// KeyScope is whom a provider key belongs to.
type KeyScope string

// The owners of keys.
const (
	ScopeOrganization KeyScope = "organization"
	ScopeChannel      KeyScope = "channel"
	ScopePerson       KeyScope = "person"
)

// Secret is a provider key in plain text. It prints as a placeholder, so
// a Call or Charge in a log line or error never shows it.
type Secret string

// String implements fmt.Stringer.
func (Secret) String() string { return "[secret]" }

// GoString implements fmt.GoStringer, for %#v.
func (Secret) GoString() string { return "[secret]" }

// LogValue implements slog.LogValuer.
func (Secret) LogValue() slog.Value { return slog.StringValue("[secret]") }

// PayerOf is the side that pays what t started (docs/explanation/assistants.md#who-pays): a mention the
// channel's, a direct conversation, a slash command, an evaluation and a person's task
// the person's own. A follow-up pays as the run that set it was asked
// (BilledAs).
func PayerOf(t Trigger) Payer {
	if t == TriggerDirect || t == TriggerCommand || t == TriggerTask || t == TriggerEvaluation {
		return PayerPersonal
	}
	return PayerChannel
}

// BilledAs is the trigger billing resolves the keys of a run by: a
// follow-up set in a direct conversation of the person with the
// assistant is billed as a direct question there, any other as a mention.
func BilledAs(r Run) Trigger {
	if r.Trigger != TriggerFollowUp {
		return r.Trigger
	}
	if r.Payer == PayerPersonal {
		return TriggerDirect
	}
	return TriggerMention
}

// Usage is what a run used and cost, as the provider reported it.
type Usage struct {
	// Model is the model that answered.
	Model            string
	InputTokens      int
	OutputTokens     int
	CacheReadTokens  int
	CacheWriteTokens int
	// CostUSD is rho-llm's estimate from its price list; 0 for an
	// unpriced model.
	CostUSD float64
	// CutOff says the answer reached MaxTokens.
	CutOff bool
	// Tools and Skills name what the run called and read, once each, so
	// a rating belongs to what produced the answer.
	Tools  []string
	Skills []string
}

// OrEstimate is u, or est when the provider reported neither tokens nor a
// cost for a call that was stopped at its time: such a call is never settled at
// nothing. A model the provider named is kept.
func (u Usage) OrEstimate(est Usage) Usage {
	if u.InputTokens+u.OutputTokens+u.CacheReadTokens+u.CacheWriteTokens > 0 || u.CostUSD > 0 {
		return u
	}
	est.Model = cmp.Or(u.Model, est.Model)
	est.Tools, est.Skills = u.Tools, u.Skills
	return est
}

// Plus is u and v together: two calls of one run.
func (u Usage) Plus(v Usage) Usage {
	u.InputTokens += v.InputTokens
	u.OutputTokens += v.OutputTokens
	u.CacheReadTokens += v.CacheReadTokens
	u.CacheWriteTokens += v.CacheWriteTokens
	u.CostUSD += v.CostUSD
	if v.Model != "" {
		u.Model = v.Model
	}
	u.CutOff = v.CutOff
	for _, t := range v.Tools {
		u.Tools = WithName(u.Tools, t)
	}
	for _, s := range v.Skills {
		u.Skills = WithName(u.Skills, s)
	}
	return u
}

// WithName adds name to names once.
func WithName(names []string, name string) []string {
	if slices.Contains(names, name) {
		return names
	}
	return append(names, name)
}

// workflowPayer is the side a workflow's step is billed to: a person's
// own workflow's is its person's, any other the channel's (docs/explanation/workflows.md,
// "Billing").
func workflowPayer(w *wakes.Wake) Payer {
	if w.Personal {
		return PayerPersonal
	}
	return PayerChannel
}
