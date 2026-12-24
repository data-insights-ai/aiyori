// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// The steps that leave something with another module for people: an entry
// of the record, a reminder.

// Record keeps a channel's record of decisions, questions and action
// items; the memory module answers it.
type Record interface {
	// Propose stores entries as proposals of the caller, each linked to a
	// message of the channel; a fixed id makes it idempotent.
	Propose(ctx context.Context, in memory.Proposal) ([]memory.Entry, error)
	// Decided is what a person made of the run's proposal id, checking no
	// caller: an entry of another run counts as rejected.
	Decided(ctx context.Context, id, workflowRunID uuid.UUID) (memory.Decision, error)
}

// Decided wakes the run whose record step waits on the proposal linked to
// messageID: a person accepted or rejected it (memory's
// channel-entry.decided). A message no run waits on wakes nothing.
func (s *Service) Decided(ctx context.Context, messageID uuid.UUID) error {
	_, err := s.p.Store.WakeStep(ctx, messageID, s.p.Now())
	return err
}

// entry posts the step's text in its place, as a post does, and proposes
// it to the channel's record as an entry linked to that message, by the
// workflow's account for the workflow's owner: the message is how the
// proposal reaches people, and whoever may post there confirms or rejects
// it (docs/explanation/workflows.md, "Autonomy"). An action item or a question may name its
// owner. The entry's id derives from the step's effect id, so a job that
// runs twice proposes once.
//
// A step set to wait waits, after it proposed, for a person's decision
// (memory's channel-entry.decided wakes it by its message, the round at
// its deadline) and gives accepted or rejected, or that it timed out; an
// entry in effect goes on at once.
func (s *Service) entry(ctx context.Context, a act) (outcome, error) {
	if waits(a) && a.r.Data["steps."+a.step.ID+".entry"] != "" {
		return s.awaitDecision(ctx, a)
	}
	var owner uuid.UUID
	if v, _ := a.step.Fields["ownerId"].(string); v != "" {
		var err error
		if owner, err = targetOf(a, "ownerId"); err != nil {
			return outcome{failed: workflows.ErrorStepFailed}, nil //nolint:nilerr // a person the run does not hold fails the step
		}
	}
	p, failed, err := s.postStep(ctx, a, "text", nil)
	if err != nil || failed != nil {
		return deref(failed), err
	}
	text, err := s.fill(a, "text")
	if err != nil {
		return outcome{}, err
	}
	kind, _ := a.step.Fields["entryKind"].(string)
	material, err := s.runMaterial(a)
	if err != nil {
		return outcome{}, err
	}
	// The owner comes from the definition, which a person wrote: no
	// automation chose it (docs/explanation/documents-and-polls.md, "Foreign input does not act unseen").
	in := memory.NewEntry{ID: entryID(a.claim.EffectID), Kind: memory.Kind(kind), Text: text, MessageID: p.m.ID, OwnerID: owner, OwnerByPerson: true}
	entries, err := s.p.Record.Propose(p.as, memory.Proposal{
		ChannelID: p.place, For: actorID(a.w), WorkflowRunID: a.r.ID, Propose: a.w.Autonomy == identity.AutonomyPropose,
		Material: material, Entries: []memory.NewEntry{in},
	})
	if recordRefused(err) {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	if err != nil {
		return outcome{}, err
	}
	return proposed(a, p, entries[0]), nil
}

// proposed is how a record step goes on from the entry the record gave
// it: at once, or, set to wait for a proposal, waiting.
func proposed(a act, p posted, e memory.Entry) outcome {
	key := "steps." + a.step.ID + "."
	p.values[key+"entry"] = e.ID.String()
	p.values[key+"inEffect"] = strconv.FormatBool(e.InEffect())
	effect := map[string]string{"messageId": p.m.ID.String(), "entryId": e.ID.String()}
	// A job before this one proposed already, and its move failed: a
	// person decided meanwhile.
	switch {
	case e.Rejected && waits(a):
		decided(p.values, key, memory.DecisionRejected, false, effect)
	case !waits(a) || e.Acting || e.Rejected:
	case e.State == memory.StateConfirmed:
		decided(p.values, key, memory.DecisionAccepted, false, effect)
	default:
		// The step's acting is audited when it goes on (awaitDecision).
		return outcome{waitUntil: deadlineOf(a), values: p.values}
	}
	return outcome{values: p.values, acted: acted(a, p.place, effect)}
}

// recordRefused reports whether the record refused a proposal, which
// fails the step; any other error may pass, and River retries.
func recordRefused(err error) bool {
	return refused(err) || errors.Is(err, chat.ErrEncrypted) || errors.Is(err, memory.ErrInvalidInput) ||
		errors.Is(err, memory.ErrForbidden) || errors.Is(err, memory.ErrConflict) || errors.Is(err, memory.ErrNotFound)
}

// waits reports whether a record step waits for its proposal's decision.
func waits(a act) bool {
	w, _ := a.step.Fields["wait"].(bool)
	return w
}

// awaitDecision is a waiting record step woken: by a decision on its
// proposal, which it reads from the record, or at its deadline. Nothing
// is posted or proposed again: a rejected proposal is gone, and proposing
// it once more would bring it back.
func (s *Service) awaitDecision(ctx context.Context, a act) (outcome, error) {
	key := "steps." + a.step.ID + "."
	id, err := uuid.Parse(a.r.Data[key+"entry"])
	if err != nil {
		return outcome{failed: workflows.ErrorStepFailed}, nil //nolint:nilerr // a run whose entry is unreadable cannot go on with it
	}
	decision, err := s.p.Record.Decided(ctx, id, a.r.ID)
	if errors.Is(err, memory.ErrConflict) {
		// Not the run's proposal: asking again would not change that.
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	if err != nil {
		return outcome{}, err
	}
	timedOut := decision == memory.DecisionOpen
	if timedOut && a.now.Before(deadlineOf(a)) {
		return outcome{waitUntil: deadlineOf(a)}, nil
	}
	place, err := s.place(a)
	if err != nil {
		return outcome{failed: workflows.ErrorStepFailed}, nil //nolint:nilerr // a place the engine cannot read fails the step
	}
	values := map[string]string{}
	effect := map[string]string{"messageId": a.r.Data[key+"message"], "entryId": id.String()}
	decided(values, key, decision, timedOut, effect)
	return outcome{values: values, acted: acted(a, place, effect)}, nil
}

// decided puts a decision into a waiting record step's results and its
// audit entry: an accepted proposal is in effect.
func decided(values map[string]string, key string, d memory.Decision, timedOut bool, effect map[string]string) {
	if d != memory.DecisionOpen {
		values[key+"decision"] = string(d)
		effect["decision"] = string(d)
	}
	if d == memory.DecisionAccepted {
		values[key+"inEffect"] = "true"
	}
	values[key+"timedOut"] = strconv.FormatBool(timedOut)
}

// readBefore is how many messages before an agent step's answer a
// record step hands the record as what that assistant read.
const readBefore = 200

// runMaterial is what the run read and was given, against which the
// record checks the entry for foreign input: the step's text as its owner
// wrote it, with the people and ids it names but none of the texts; every
// message the run holds (the trigger's, the steps'), which the record
// reads again to see who wrote it; for an assistant's answer the messages
// before it in its conversation, which its assistant read; and the run's
// other values, which no person wrote here (a command's text, a form's).
func (s *Service) runMaterial(a act) ([]memory.Material, error) {
	written, err := s.written(a, "text")
	if err != nil {
		return nil, err
	}
	// A workspace workflow's text counts as its account's, no person's:
	// what only it carries (a link, a mention) stays a proposal.
	out := []memory.Material{{Origin: memory.Origin{Kind: memory.OriginInstruction, ID: a.step.ID}, Text: written, Author: actorID(a.w)}}
	types := definition.TypesOf(a.prog.TriggerKind(), a.prog.StepKinds())
	for _, key := range slices.Sorted(maps.Keys(a.r.Data)) {
		v := a.r.Data[key]
		id, err := uuid.Parse(v)
		typ, _ := definition.TypeOf(types, key)
		switch {
		// A text stays one, also when it looks like an id: an outside
		// service that names a message does not make it the run's.
		case err == nil && typ != definition.ValueText && strings.HasSuffix(key, ".message"):
			out = append(out, memory.Material{Origin: memory.Origin{Kind: memory.OriginMessage, ID: v}})
			read, err := s.readBefore(a, id)
			if err != nil {
				return nil, err
			}
			out = append(out, read...)
		case err == nil && typ != definition.ValueText:
		case strings.HasPrefix(key, "trigger."):
			out = append(out, memory.Material{Origin: memory.Origin{Kind: memory.OriginTrigger}, Text: v})
		default:
			out = append(out, memory.Material{Origin: memory.Origin{Kind: memory.OriginToolResult}, Text: v})
		}
	}
	return out, nil
}

// readBefore is, for an assistant's answer, the messages its assistant
// read: those before it in its thread, or in its channel, as the owner
// reads them. Any other message, or one the owner no longer reads, adds
// nothing.
func (s *Service) readBefore(a act, id uuid.UUID) ([]memory.Material, error) {
	m, err := s.p.Chat.Message(a.owner, id)
	if refused(err) || err == nil && m.Answer.State == "" {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var page chat.Page[chat.MessageView]
	if m.ThreadRootID != (uuid.UUID{}) {
		page, err = s.p.Chat.Replies(a.owner, m.ThreadRootID, id, readBefore)
		page.Items = append(page.Items, chat.MessageView{ID: m.ThreadRootID})
	} else {
		page, err = s.p.Chat.Messages(a.owner, m.ChannelID, id, readBefore)
	}
	if refused(err) {
		return nil, nil
	}
	out := make([]memory.Material, len(page.Items))
	for i, v := range page.Items {
		out[i] = memory.Material{Origin: memory.Origin{Kind: memory.OriginMessage, ID: v.ID.String()}}
	}
	return out, err
}

// written is a step's text field as its owner wrote it: the people,
// places, entries and other ids it names filled in, every text, choice or
// message's text left out, since a person did not write those here.
func (s *Service) written(a act, field string) (string, error) {
	text, _ := a.step.Fields[field].(string)
	shown, types := s.shown(a), definition.TypesOf(a.prog.TriggerKind(), a.prog.StepKinds())
	return engine.Fill(text, func(ref string) (string, bool, error) {
		switch types[ref] {
		case definition.ValuePerson, definition.ValuePlace, definition.ValueEntry, definition.ValueDocument,
			definition.ValueNumber, definition.ValueTime, definition.ValueYesNo:
			return shown(ref)
		}
		return "", true, nil
	})
}

// entryID is the id of the entry a step proposes: fixed by the step's
// effect id, which is its message's.
func entryID(effect uuid.UUID) uuid.UUID {
	return notify.DerivedID(effect, "workflows.entry", uuid.UUID{})
}

// entryText is the text of the entry a run's value names (prefix.entry),
// read now as what acts for the run: an edited entry is the new text, a
// removed one, or one in a place the actor no longer reads, has none.
// ok is false when the run names no entry there.
func (s *Service) entryText(a act, prefix string) (text string, ok bool, err error) {
	id, perr := uuid.Parse(a.r.Data[prefix+".entry"])
	if perr != nil || s.p.Entries == nil {
		return "", false, nil
	}
	e, err := s.p.Entries.Entry(a.owner, id)
	switch {
	case errors.Is(err, memory.ErrNotFound), refused(err):
		return "", true, nil
	case err != nil:
		return "", true, err
	}
	return e.Text, true, nil
}

// documentTitle is the title of the document a run's value names
// (prefix.document), read now as entryText reads an entry: its message
// keeps the title it was created with.
func (s *Service) documentTitle(a act, prefix string) (title string, ok bool, err error) {
	id, perr := uuid.Parse(a.r.Data[prefix+".document"])
	if perr != nil || s.p.Documents == nil {
		return "", false, nil
	}
	d, err := s.p.Documents.Document(a.owner, id)
	if errors.Is(err, documents.ErrNotFound) || refused(err) {
		return "", true, nil
	}
	return d.Title, true, err
}

// Reminders sets a person's reminders that another module decided on;
// the reminders module answers it.
type Reminders interface {
	// RemindFromWorkflow sets a reminder for person as the calling
	// workflow's account, named as its setter and held to its own bound;
	// in.ID makes it idempotent.
	RemindFromWorkflow(ctx context.Context, person uuid.UUID, in reminders.NewReminder) (reminders.Reminder, error)
}

// remind sets a reminder for the person the step names, set by the
// workflow's account so the person sees that a workflow set it. The
// person must read the run's channel, as a mention there would reach
// them: a workflow reminds nobody outside the place it belongs to. The
// step's effect id is the reminder's, so a job that runs twice sets it
// once.
func (s *Service) remind(ctx context.Context, a act) (outcome, error) {
	person, err := targetOf(a, "personId")
	if err != nil {
		return outcome{failed: workflows.ErrorStepFailed}, nil //nolint:nilerr // a person the run does not hold fails the step
	}
	switch err := s.reminds(ctx, a, person); {
	case refused(err):
		return outcome{failed: workflows.ErrorStepFailed}, nil
	case err != nil:
		return outcome{}, err
	}
	text, err := s.fill(a, "text")
	if err != nil {
		return outcome{}, err
	}
	as, failed, err := s.setter(ctx, a)
	if err != nil || failed != nil {
		return deref(failed), err
	}
	minutes, _ := a.step.Fields["inMinutes"].(float64)
	// A reminder is due after now: one "at once", or whose time passed
	// while the job waited, comes a minute from now.
	at := a.claim.StartedAt.Add(time.Duration(minutes) * time.Minute)
	if soon := a.now.Add(time.Minute); at.Before(soon) {
		at = soon
	}
	in := reminders.NewReminder{ID: a.claim.EffectID, Text: text, RemindAt: at}
	_, err = s.p.Reminders.RemindFromWorkflow(as, person, in)
	if errors.Is(err, reminders.ErrInvalidInput) || errors.Is(err, reminders.ErrForbidden) || errors.Is(err, reminders.ErrConflict) {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	if err != nil {
		return outcome{}, err
	}
	return outcome{values: map[string]string{}, acted: acted(a, a.r.ChannelID, map[string]string{"personId": person.String(), "reminderId": in.ID.String()})}, nil
}

// reminds is nil when the step may remind person: one who reads the
// run's channel, as a mention there would reach them. A person's own
// workflow, which has no channel, reminds its person, and anyone else
// only where they read the trigger's place.
func (s *Service) reminds(ctx context.Context, a act, person uuid.UUID) error {
	if !a.w.Personal() {
		return s.p.Chat.Readable(ctx, person, a.r.ChannelID)
	}
	if person == a.w.OwnerID {
		return nil
	}
	place, err := uuid.Parse(a.r.Data["trigger.place"])
	if err != nil {
		return chat.ErrForbidden
	}
	return s.p.Chat.Readable(ctx, person, place)
}

// setter is who sets a step's reminder: the workflow's own account, in
// the run's channel, or a person's own workflow's person.
func (s *Service) setter(ctx context.Context, a act) (context.Context, *outcome, error) {
	if a.w.Personal() {
		return a.owner, nil, nil
	}
	return s.account(ctx, a, a.r.ChannelID)
}
