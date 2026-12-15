// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
)

// act is one step to do, for the owner in owner.
type act struct {
	owner context.Context
	w     workflows.Workflow
	r     workflows.Run
	prog  engine.Program
	step  engine.Step
	claim workflows.StepRun
	now   time.Time
}

// act does a step. A step the owner may not do is an outcome that failed;
// an error is what may pass, which River retries.
func (s *Service) act(ctx context.Context, a act) (outcome, error) {
	switch a.step.Kind {
	case "wait":
		return s.wait(a), nil
	case "condition":
		return s.condition(a)
	case "post":
		return s.post(ctx, a)
	}
	// The other kinds of the catalog run in a later part of this release.
	return outcome{failed: workflows.ErrorUnavailable}, nil
}

// wait ends at its time, counted from when the step started, so a run
// woken early or twice waits for the same time.
func (s *Service) wait(a act) outcome {
	until := engine.WaitUntil(a.step.Fields, a.claim.StartedAt)
	if a.now.Before(until) {
		return outcome{waitUntil: until}
	}
	return outcome{}
}

// condition goes into then when its comparisons hold, else into
// otherwise, or on after it when it has none.
func (s *Service) condition(a act) (outcome, error) {
	holds, err := engine.Holds(a.step.Fields, s.resolver(a))
	if err != nil {
		return outcome{}, err
	}
	list := "otherwise"
	if holds {
		list = "then"
	}
	return outcome{into: a.prog.Into(a.step.Path, list), values: map[string]string{}}, nil
}

// post posts the step's text in its place as the workflow's service
// account, once the owner may post there: the owner's rights at this
// moment decide, the account only carries the message (ADR 0037,
// "Identity"). The account joins a place the first time it posts there,
// added by the owner, as an incoming webhook's account does.
func (s *Service) post(ctx context.Context, a act) (outcome, error) {
	place, msg, failed, err := s.message(a)
	if err != nil || failed != nil {
		return deref(failed), err
	}
	account, err := s.account(ctx, a, place)
	if refused(err) {
		return outcome{failed: workflows.ErrorPlaceLost, lost: true}, nil
	}
	if err != nil {
		return outcome{}, err
	}
	msg.ID = a.claim.EffectID
	m, err := s.p.Chat.Post(identity.WithPrincipal(ctx, identity.Principal{UserID: account, Role: identity.RoleMember}), place, msg)
	if refused(err) {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	if err != nil {
		return outcome{}, err
	}
	s.acted(ctx, a, place, m.ID)
	values := map[string]string{"steps." + a.step.ID + ".message": m.ID.String()}
	if msg.ThreadRootID == (uuid.UUID{}) && threadMode(a.step) == "run" {
		values[runThread(place)] = m.ID.String()
	}
	return outcome{values: values}, nil
}

// message is the post a step makes and its place, once chat said the
// owner may post it there; failed when the owner may not.
func (s *Service) message(a act) (uuid.UUID, chat.NewMessage, *outcome, error) {
	lost := &outcome{failed: workflows.ErrorPlaceLost, lost: true}
	place, err := s.place(a)
	if err != nil {
		return uuid.UUID{}, chat.NewMessage{}, &outcome{failed: workflows.ErrorStepFailed}, nil //nolint:nilerr // a place the engine cannot read fails the step
	}
	c, err := s.p.Chat.Channel(a.owner, place)
	if refused(err) || err == nil && (c.Encrypted || c.Kind == chat.KindDirect) {
		return place, chat.NewMessage{}, lost, nil
	}
	if err != nil {
		return place, chat.NewMessage{}, nil, err
	}
	text, err := s.fill(a, "text")
	if err != nil {
		return place, chat.NewMessage{}, nil, err
	}
	root, err := s.thread(a, place)
	if err != nil {
		return place, chat.NewMessage{}, nil, err
	}
	msg := chat.NewMessage{Markdown: text, ThreadRootID: root}
	if err := s.p.Chat.CanPost(a.owner, place, msg); err != nil {
		if refused(err) {
			return place, msg, lost, nil
		}
		return place, msg, nil, err
	}
	return place, msg, nil, nil
}

func deref(o *outcome) outcome {
	if o == nil {
		return outcome{}
	}
	return *o
}

// acted audits a step's effect for the workflow's owner, by ids only.
func (s *Service) acted(ctx context.Context, a act, place, messageID uuid.UUID) {
	s.p.Audit.Record(ctx, audit.Entry{
		Action: audit.WorkflowStepActed, Target: target(a.r), Actor: a.w.OwnerID, Outcome: audit.OutcomeSuccess,
		Details: map[string]string{
			"workflowId": a.w.ID.String(), "runId": a.r.ID.String(), "step": a.step.ID, "kind": a.step.Kind,
			"place": place.String(), "messageId": messageID.String(),
		},
	})
}

// place is the step's place: an id written in the definition, a place the
// engine produced ({{trigger.place}}), or the run's channel.
func (s *Service) place(a act) (uuid.UUID, error) {
	v, _ := a.step.Fields["place"].(string)
	if v == "" {
		return a.r.ChannelID, nil
	}
	if ref, ok := strings.CutPrefix(v, "{{"); ok {
		v = a.r.Data[strings.TrimSpace(strings.TrimSuffix(ref, "}}"))]
	}
	return uuid.Parse(v)
}

// thread is the root of the thread a post goes to: none, the trigger's
// message's thread where the post goes to that message's place, or one
// thread of the run per place (the default), started by its first post.
func (s *Service) thread(a act, place uuid.UUID) (uuid.UUID, error) {
	switch threadMode(a.step) {
	case "none":
		return uuid.UUID{}, nil
	case "trigger":
		id, err := uuid.Parse(a.r.Data["trigger.message"])
		if err != nil || a.r.Data["trigger.place"] != place.String() {
			return uuid.UUID{}, nil //nolint:nilerr // a run without a trigger's message there posts in the place
		}
		m, err := s.p.Chat.Message(a.owner, id)
		if refused(err) || err == nil && m.Deleted() {
			return uuid.UUID{}, nil
		}
		if err != nil {
			return uuid.UUID{}, err
		}
		return cmp.Or(m.ThreadRootID, m.ID), nil
	}
	root, err := uuid.Parse(a.r.Data[runThread(place)])
	if err != nil {
		return uuid.UUID{}, nil //nolint:nilerr // the run's first post there starts its thread
	}
	return root, nil
}

func threadMode(st engine.Step) string {
	mode, _ := st.Fields["thread"].(string)
	return cmp.Or(mode, "run")
}

// runThread is the name under which a run keeps its thread in a place.
func runThread(place uuid.UUID) string { return "run.thread." + place.String() }

// account is the workflow's service account, made at its first post and
// a member of place: the owner adds it where it is not, which chat checks
// as the owner adding anyone.
func (s *Service) account(ctx context.Context, a act, place uuid.UUID) (uuid.UUID, error) {
	id := a.w.AccountID
	if id == (uuid.UUID{}) {
		var err error
		if id, err = s.makeAccount(ctx, a); err != nil {
			return uuid.UUID{}, err
		}
	}
	joined, err := s.p.Chat.Channel(identity.WithPrincipal(ctx, identity.Principal{UserID: id, Role: identity.RoleMember}), place)
	if err == nil && joined.Role != "" {
		return id, nil
	}
	if _, err := s.p.Chat.AddMember(a.owner, place, id); err != nil {
		return uuid.UUID{}, fmt.Errorf("add the workflow's account to %s: %w", place, err)
	}
	return id, nil
}

// makeAccount makes the workflow's service account, by its owner, and
// keeps the first a workflow got when two jobs made one at once.
func (s *Service) makeAccount(ctx context.Context, a act) (uuid.UUID, error) {
	made, err := s.p.Accounts.CreateIntegrationAccount(a.owner, accountName(a.w.Name))
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("create the workflow's account: %w", err)
	}
	id, err := s.p.Store.SetAccount(ctx, a.w.ID, made.ID)
	if err != nil || id == made.ID {
		return id, err
	}
	// Another job made one first: this one is never used.
	if err := s.p.Accounts.DisableIntegrationAccount(a.owner, made.ID); err != nil {
		s.p.Logger.LogAttrs(ctx, slog.LevelWarn, "workflows: disable a spare account",
			slog.String("account", made.ID.String()), slog.Any("error", err))
	}
	return id, nil
}

// accountName is how a workflow's account is shown: as a workflow.
func accountName(name string) string { return "Workflow: " + name }

// fill is the text field name with its references filled.
func (s *Service) fill(a act, name string) (string, error) {
	text, _ := a.step.Fields[name].(string)
	return engine.Fill(text, s.shown(a))
}

// shown resolves a reference for a text a person reads: a person as a
// mention, a text with its mentions escaped, so no value a person typed
// mentions a whole channel; ids as they are.
func (s *Service) shown(a act) engine.Resolve {
	resolve := s.resolver(a)
	types := s.types(a.prog)
	return func(ref string) (string, bool, error) {
		v, ok, err := resolve(ref)
		if err != nil || !ok {
			return v, ok, err
		}
		switch types[ref] {
		case definition.ValuePerson:
			return "<@" + v + ">", true, nil
		case definition.ValueText, definition.ValueChoice:
			return mentions.Escape(v), true, nil
		}
		return v, true, nil
	}
}

// resolver reads a reference of the run: a value it holds, or a
// message's text, read now as the owner through chat (ADR 0037,
// "Messages are read, not copied"): an edited text is the new one, a
// deleted one is gone.
func (s *Service) resolver(a act) engine.Resolve {
	return func(ref string) (string, bool, error) {
		if v, ok := a.r.Data[ref]; ok {
			return v, true, nil
		}
		prefix, ok := strings.CutSuffix(ref, ".text")
		if !ok {
			return "", false, nil
		}
		id, err := uuid.Parse(a.r.Data[prefix+".message"])
		if err != nil {
			return "", false, nil //nolint:nilerr // no message, no text
		}
		m, err := s.p.Chat.Message(a.owner, id)
		if refused(err) || err == nil && m.Deleted() {
			return "", false, nil
		}
		if err != nil {
			return "", false, err
		}
		bodies, err := s.p.Chat.Bodies(a.owner, m.ChannelID, []uuid.UUID{id})
		if refused(err) {
			return "", false, nil
		}
		if err != nil {
			return "", false, err
		}
		v, ok := bodies[id]
		return v, ok, nil
	}
}

// types are the value types of the references a program's trigger and
// steps give.
func (s *Service) types(prog engine.Program) map[string]definition.ValueType {
	out := map[string]definition.ValueType{}
	for _, k := range definition.Triggers {
		if k.Name == prog.TriggerKind() {
			for name, t := range k.Results {
				out["trigger."+name] = t
			}
		}
	}
	for id, kind := range prog.StepKinds() {
		for _, k := range definition.Steps {
			if k.Name == kind {
				for name, t := range k.Results {
					out["steps."+id+"."+name] = t
				}
			}
		}
	}
	return out
}
