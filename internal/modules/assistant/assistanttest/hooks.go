// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistanttest

import (
	"cmp"
	"context"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Hooks is an in-memory hooks.Store and assistant.Confirmations. Deciding
// a confirmation records the job it enqueues again (Resumed) and every
// change tells its person (Told).
type Hooks struct {
	mu            sync.Mutex
	hooks         map[uuid.UUID]hooks.Hook
	confirmations map[uuid.UUID]runs.Confirmation
	resumed       []chat.AnswerJob
	spent         map[uuid.UUID]bool
	told          []uuid.UUID
	policy        *hooks.Policy
	uses          map[uuid.UUID][]use
	// UsesErr fails UseWithin, as a database that cannot count.
	UsesErr error
	// Events are the hook changes the store wrote, in order.
	Events []assistant.Event
}

// NewHooks returns an empty store.
func NewHooks() *Hooks {
	return &Hooks{hooks: map[uuid.UUID]hooks.Hook{}, confirmations: map[uuid.UUID]runs.Confirmation{}, spent: map[uuid.UUID]bool{}}
}

func (h *Hooks) lock() func() {
	h.mu.Lock()
	return h.mu.Unlock
}

// Hooks implements hooks.Store.
func (h *Hooks) Hooks(_ context.Context, scope hooks.Scope, owner uuid.UUID) ([]hooks.Hook, error) {
	defer h.lock()()
	return h.matching(func(k hooks.Hook) bool { return k.Scope == scope && k.OwnerID == owner }), nil
}

// Owners implements hooks.Store.
func (h *Hooks) Owners(_ context.Context, scope hooks.Scope) ([]hooks.Owner, error) {
	defer h.lock()()
	counts := map[uuid.UUID]int{}
	for _, k := range h.hooks {
		if k.Scope == scope {
			counts[k.OwnerID]++
		}
	}
	out := make([]hooks.Owner, 0, len(counts))
	for id, n := range counts {
		out = append(out, hooks.Owner{ID: id, Hooks: n})
	}
	slices.SortFunc(out, func(a, b hooks.Owner) int {
		return cmp.Or(cmp.Compare(b.Hooks, a.Hooks), cmp.Compare(a.ID.String(), b.ID.String()))
	})
	return out, nil
}

// Bound implements hooks.Store.
func (h *Hooks) Bound(_ context.Context, s runs.RunScope) ([]hooks.Hook, error) {
	defer h.lock()()
	return h.matching(func(k hooks.Hook) bool {
		switch k.Scope {
		case hooks.ScopeOrganization:
			return true
		case hooks.ScopeAssistant:
			return k.OwnerID == s.AssistantID
		case hooks.ScopeChannel:
			return s.ChannelID != (uuid.UUID{}) && k.OwnerID == s.ChannelID
		case hooks.ScopePerson:
			return s.PersonID != (uuid.UUID{}) && k.OwnerID == s.PersonID ||
				k.Action == hooks.ActionTrust && s.AskerID != (uuid.UUID{}) && k.OwnerID == s.AskerID
		}
		return false
	}), nil
}

func (h *Hooks) matching(keep func(hooks.Hook) bool) []hooks.Hook {
	var out []hooks.Hook
	for _, k := range h.hooks {
		if keep(k) {
			out = append(out, k)
		}
	}
	slices.SortFunc(out, func(a, b hooks.Hook) int { return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), a.ID.Compare(b.ID)) })
	return out
}

// Hook implements hooks.Store.
func (h *Hooks) Hook(_ context.Context, id uuid.UUID) (hooks.Hook, error) {
	defer h.lock()()
	k, ok := h.hooks[id]
	if !ok {
		return hooks.Hook{}, assistant.ErrNotFound
	}
	return k, nil
}

// InsertHook implements hooks.Store.
func (h *Hooks) InsertHook(_ context.Context, k hooks.Hook, ev assistant.Event) error {
	defer h.lock()()
	for _, other := range h.hooks {
		if other.Scope == k.Scope && other.OwnerID == k.OwnerID && other.Name == k.Name {
			return fmt.Errorf("%w: name", assistant.ErrConflict)
		}
	}
	h.hooks[k.ID] = k
	h.Events = append(h.Events, ev)
	return nil
}

// DeleteHook implements hooks.Store.
func (h *Hooks) DeleteHook(_ context.Context, id uuid.UUID, ev assistant.Event) error {
	defer h.lock()()
	if _, ok := h.hooks[id]; !ok {
		return assistant.ErrNotFound
	}
	delete(h.hooks, id)
	h.Events = append(h.Events, ev)
	return nil
}

// PendingConfirmations implements hooks.Store.
func (h *Hooks) PendingConfirmations(_ context.Context, personID uuid.UUID, t time.Time) ([]runs.Confirmation, error) {
	defer h.lock()()
	return h.confirmationsWhere(func(c runs.Confirmation) bool {
		return c.Job.RequestedBy == personID && c.Kind != runs.ConfirmationSandbox && c.State == runs.ConfirmationPending && c.ExpiresAt.After(t)
	}), nil
}

func (h *Hooks) confirmationsWhere(keep func(runs.Confirmation) bool) []runs.Confirmation {
	var out []runs.Confirmation
	for _, c := range h.confirmations {
		if keep(c) {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b runs.Confirmation) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), a.ID.Compare(b.ID))
	})
	return out
}

// Confirmation implements hooks.Store.
func (h *Hooks) Confirmation(_ context.Context, id uuid.UUID) (runs.Confirmation, error) {
	defer h.lock()()
	c, ok := h.confirmations[id]
	if !ok {
		return runs.Confirmation{}, assistant.ErrNotFound
	}
	return c, nil
}

// Decide implements hooks.Store.
func (h *Hooks) Decide(_ context.Context, c runs.Confirmation, state runs.ConfirmationState, readGranted bool, at time.Time) (bool, error) {
	defer h.lock()()
	// Only the row the person saw, as the store decides it.
	if !h.asShown(c) || !h.settle(c.ID, state, at) {
		return false, nil
	}
	decided := h.confirmations[c.ID]
	decided.ReadGranted, decided.Answer = readGranted, c.Answer
	if state == runs.ConfirmationConfirmed {
		decided.ConfirmedBy = c.Job.RequestedBy
	}
	h.confirmations[c.ID] = decided
	j := h.confirmations[c.ID].Job
	j.Confirmation = c.ID
	h.resumed = append(h.resumed, j)
	return true, nil
}

// Spend implements hooks.Store.
func (h *Hooks) Spend(_ context.Context, id uuid.UUID, _ time.Time) (bool, error) {
	defer h.lock()()
	c, ok := h.confirmations[id]
	if !ok || c.State != runs.ConfirmationConfirmed || c.Kind == runs.ConfirmationSandbox || c.ConfirmedBy == (uuid.UUID{}) || h.spent[id] {
		return false, nil
	}
	h.spent[id] = true
	return true, nil
}

// asShown says whether c is the stored confirmation: its call, reply,
// conversation, asker and time.
func (h *Hooks) asShown(c runs.Confirmation) bool {
	stored, ok := h.confirmations[c.ID]
	return ok && reflect.DeepEqual(stored.Call, c.Call) && stored.Job.ReplyID == c.Job.ReplyID && stored.Job.ChannelID == c.Job.ChannelID &&
		stored.Job.RequestedBy == c.Job.RequestedBy && stored.CreatedAt.Equal(c.CreatedAt)
}

// settle moves a pending confirmation to state and tells its person.
func (h *Hooks) settle(id uuid.UUID, state runs.ConfirmationState, at time.Time) bool {
	c, ok := h.confirmations[id]
	if !ok || c.State != runs.ConfirmationPending {
		return false
	}
	c.State, c.DecidedAt = state, &at
	if state == runs.ConfirmationExpired {
		c.Turns, c.Job.Wake = nil, nil
	}
	h.confirmations[id] = c
	h.told = append(h.told, c.Job.RequestedBy)
	return true
}

// Ask implements assistant.Confirmations.
func (h *Hooks) Ask(_ context.Context, c runs.Confirmation) error {
	if err := takes(c); err != nil {
		return err
	}
	defer h.lock()()
	for id, other := range h.confirmations {
		if other.Job.ReplyID == c.Job.ReplyID && other.State == runs.ConfirmationPending {
			h.settle(id, runs.ConfirmationExpired, c.CreatedAt)
		}
	}
	h.confirmations[c.ID] = c
	h.told = append(h.told, c.Job.RequestedBy)
	return nil
}

// Latest implements assistant.Confirmations.
func (h *Hooks) Latest(_ context.Context, replyID uuid.UUID) (runs.Confirmation, error) {
	defer h.lock()()
	list := h.confirmationsWhere(func(c runs.Confirmation) bool { return c.Job.ReplyID == replyID })
	if len(list) == 0 {
		return runs.Confirmation{}, assistant.ErrNotFound
	}
	return list[len(list)-1], nil
}

// Expire implements assistant.Confirmations.
func (h *Hooks) Expire(_ context.Context, id uuid.UUID, at time.Time) (bool, error) {
	defer h.lock()()
	return h.settle(id, runs.ConfirmationExpired, at), nil
}

// Take implements assistant.Confirmations.
func (h *Hooks) Take(_ context.Context, id uuid.UUID, by runs.Resumer, _ time.Time) (bool, error) {
	defer h.lock()()
	c, ok := h.confirmations[id]
	if !ok || c.ResumedBy != "" || (c.State != runs.ConfirmationConfirmed && c.State != runs.ConfirmationRefused) {
		return false, nil
	}
	c.ResumedBy, c.Turns, c.Job.Wake = by, nil, nil
	h.confirmations[id] = c
	return true, nil
}

// Expired implements assistant.Confirmations.
func (h *Hooks) Expired(_ context.Context, t time.Time, limit int) ([]runs.Confirmation, error) {
	defer h.lock()()
	list := h.confirmationsWhere(func(c runs.Confirmation) bool {
		return c.State == runs.ConfirmationPending && !c.ExpiresAt.After(t)
	})
	// The earliest end first, as the store lists them.
	slices.SortStableFunc(list, func(a, b runs.Confirmation) int {
		return cmp.Or(a.ExpiresAt.Compare(b.ExpiresAt), a.ID.Compare(b.ID))
	})
	return list[:min(limit, len(list))], nil
}

// Prune implements assistant.Confirmations.
func (h *Hooks) Prune(_ context.Context, before, decidedBefore time.Time) error {
	defer h.lock()()
	for id, c := range h.confirmations {
		if c.State != runs.ConfirmationPending && c.CreatedAt.Before(before) {
			delete(h.confirmations, id)
			continue
		}
		decided := c.State == runs.ConfirmationConfirmed || c.State == runs.ConfirmationRefused
		if decided && c.DecidedAt != nil && c.DecidedAt.Before(decidedBefore) {
			c.Turns, c.Job.Wake = nil, nil
			h.confirmations[id] = c
		}
	}
	return nil
}

// Resumed returns the jobs decisions enqueued, as the queue enqueues them
// (naming their confirmation), in order, and forgets them.
func (h *Hooks) Resumed() []chat.AnswerJob {
	defer h.lock()()
	out := h.resumed
	h.resumed = nil
	return out
}

// Told returns the people told of a change of their confirmations.
func (h *Hooks) Told() []uuid.UUID {
	defer h.lock()()
	return slices.Clone(h.told)
}

// ConfirmationsBy implements hooks.Store.
func (h *Hooks) ConfirmationsBy(_ context.Context, personID uuid.UUID) ([]runs.Confirmation, error) {
	defer h.lock()()
	return h.confirmationsWhere(func(c runs.Confirmation) bool { return c.Job.RequestedBy == personID }), nil
}

// ErasePerson implements hooks.Store.
func (h *Hooks) ErasePerson(_ context.Context, personID uuid.UUID, t time.Time) error {
	defer h.lock()()
	for id, k := range h.hooks {
		if k.Scope == hooks.ScopePerson && k.OwnerID == personID {
			delete(h.hooks, id)
		}
	}
	for id, c := range h.confirmations {
		switch {
		case c.Job.RequestedBy != personID:
		case c.State != runs.ConfirmationPending:
			delete(h.confirmations, id)
		default:
			if t.Before(c.ExpiresAt) {
				c.ExpiresAt = t
			}
			c.Job.RequestedBy, c.Job.KeyID = uuid.UUID{}, uuid.UUID{}
			c.Turns, c.Job.Wake = nil, nil
			h.confirmations[id] = c
		}
	}
	return nil
}

// ReplaceHook implements hooks.Store.
func (h *Hooks) ReplaceHook(_ context.Context, k hooks.Hook, ev assistant.Event) error {
	defer h.lock()()
	for id, other := range h.hooks {
		if other.Scope == k.Scope && other.OwnerID == k.OwnerID && other.Name == k.Name {
			delete(h.hooks, id)
		}
	}
	h.hooks[k.ID] = k
	h.Events = append(h.Events, ev)
	return nil
}

// Policy implements hooks.Store.
func (h *Hooks) Policy(context.Context) (hooks.Policy, error) {
	defer h.lock()()
	if h.policy == nil {
		return hooks.DefaultPolicy(), nil
	}
	return *h.policy, nil
}

// SetPolicy implements hooks.Store.
func (h *Hooks) SetPolicy(_ context.Context, p hooks.Policy, ev assistant.Event) error {
	defer h.lock()()
	h.policy = &p
	h.Events = append(h.Events, ev)
	return nil
}
