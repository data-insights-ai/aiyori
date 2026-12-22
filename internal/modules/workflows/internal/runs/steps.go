// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"cmp"
	"context"
	"errors"
	"maps"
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
	case "parallel":
		return s.parallel(ctx, a)
	case "post":
		return s.post(ctx, a)
	case "ask":
		return s.ask(ctx, a)
	case "poll":
		return s.poll(ctx, a)
	case "record":
		return s.entry(ctx, a)
	case "remind":
		return s.remind(ctx, a)
	case "agent":
		return s.assistant(ctx, a)
	case "call":
		return s.call(ctx, a)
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
// account (postStep).
func (s *Service) post(ctx context.Context, a act) (outcome, error) {
	if answer, _ := a.step.Fields["answer"].(bool); answer {
		return s.answerCommand(ctx, a)
	}
	text, with, ok := s.postContent(a)
	if !ok {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	p, failed, err := s.postText(ctx, a, text, with)
	if err != nil || failed != nil {
		return deref(failed), err
	}
	notePosted(ctx, p.m)
	return outcome{values: p.values, acted: acted(a, p.place, map[string]string{"messageId": p.m.ID.String()})}, nil
}

// posted is a step's message as the workflow's account posted it: its
// place, the account's context, the message, and the values it gives.
type posted struct {
	place  uuid.UUID
	as     context.Context
	m      chat.MessageView
	values map[string]string
}

// postStep posts the text of a step's field in its place as the
// workflow's service account, once the owner may post there: the owner's
// rights at this moment decide, the account only carries the message
// (docs/explanation/workflows.md, "Identity"). The account joins a place the first time it
// posts there, added by the owner, as an incoming webhook's account does.
// with adds to the message what the step carries besides its text (an
// ask's buttons). The message's id is the step's effect id, so a job that
// runs twice posts once.
func (s *Service) postStep(ctx context.Context, a act, field string, with func(*chat.NewMessage)) (posted, *outcome, error) {
	return s.postText(ctx, a, func() (string, error) { return s.fill(a, field) }, with)
}

// postText is postStep of the text text gives.
func (s *Service) postText(ctx context.Context, a act, text func() (string, error), with func(*chat.NewMessage)) (posted, *outcome, error) {
	place, msg, failed, err := s.ownerPosts(a, text)
	if failed != nil && failed.lost {
		// The owner lost the place: the workflow's account leaves it, once it
		// closed what the step posted there, which only a member may.
		if err := s.closeForm(ctx, a.w, a.r.ID, a.claim); err != nil {
			return posted{}, nil, err
		}
		s.leave(ctx, a.w.AccountID, place)
	}
	if err != nil || failed != nil {
		return posted{}, failed, err
	}
	as, failed, err := s.poster(ctx, a, place, &msg)
	if err != nil || failed != nil {
		return posted{}, failed, err
	}
	msg.ID = a.claim.EffectID
	if with != nil {
		with(&msg)
	}
	m, err := s.postOnce(as, a, place, msg)
	if refused(err) {
		return posted{}, &outcome{failed: workflows.ErrorStepFailed}, nil
	}
	if err != nil {
		return posted{}, nil, err
	}
	values := map[string]string{"steps." + a.step.ID + ".message": m.ID.String()}
	if msg.ThreadRootID == (uuid.UUID{}) && threadMode(a.step) == "run" {
		values[runThread(place)] = m.ID.String()
	}
	return posted{place: place, as: as, m: m, values: values}, nil, nil
}

// postOnce posts msg as the workflow's account (as). A poll is posted
// once, for the owner: chat checks a poll's rules before it looks for the
// message's id, so a step woken, or a job run again, first reads the
// message it posted, and a rule changed since does not fail it. A new poll
// is the owner's to create (docs/explanation/workflows.md, "Identity"): the workspace's rule
// on who creates polls is checked for the owner (chat.PollsFor), whose
// rights the step acts with; posting there stays the account's.
func (s *Service) postOnce(as context.Context, a act, place uuid.UUID, msg chat.NewMessage) (chat.MessageView, error) {
	if msg.Poll == nil {
		return s.p.Chat.Post(as, place, msg)
	}
	m, err := s.p.Chat.Message(as, msg.ID)
	if err == nil {
		return m, nil
	}
	if !errors.Is(err, chat.ErrNotFound) {
		return chat.MessageView{}, err
	}
	owner, err := identity.PrincipalFrom(a.owner)
	if err != nil {
		return chat.MessageView{}, err
	}
	return s.p.Chat.Post(chat.PollsFor(as, owner), place, msg)
}

// ownerPosts is the step's place and a message there of text, once the
// owner may post it: the place is neither a direct conversation, of any
// size (but for a person's own workflow), nor encrypted, and chat lets the owner post there. Failed as
// placeLost when the owner may not, with the place, which the workflow's
// account then leaves. Every step that acts in a place checks it so.
func (s *Service) ownerPosts(a act, text func() (string, error)) (uuid.UUID, chat.NewMessage, *outcome, error) {
	lost := &outcome{failed: workflows.ErrorPlaceLost, lost: true}
	place, err := s.place(a)
	if err != nil {
		return uuid.UUID{}, chat.NewMessage{}, &outcome{failed: workflows.ErrorStepFailed}, nil //nolint:nilerr // a place the engine cannot read fails the step
	}
	c, err := s.p.Chat.Channel(a.owner, place)
	// A person's own workflow posts in their direct conversations too, as
	// they may (ADR 0037: an encrypted one alone is never a place).
	direct := err == nil && c.Kind == chat.KindDirect && !a.w.Personal()
	if refused(err) || err == nil && (c.Encrypted || direct) {
		return place, chat.NewMessage{}, lost, nil
	}
	if err != nil {
		return place, chat.NewMessage{}, nil, err
	}
	markdown, err := text()
	if err != nil {
		return place, chat.NewMessage{}, nil, err
	}
	root, err := s.thread(a, place)
	if err != nil {
		return place, chat.NewMessage{}, nil, err
	}
	msg := chat.NewMessage{Markdown: markdown, ThreadRootID: root}
	if err := s.p.Chat.CanPost(a.owner, place, msg); err != nil {
		if refused(err) {
			return place, msg, lost, nil
		}
		return place, msg, nil, err
	}
	return place, msg, nil, nil
}

// acted is the audit entry of a step's effect for the workflow's owner,
// by ids only: the step's place and what it made (effect). The move that
// keeps the step's outcome records it (settle), so it is recorded once.
func acted(a act, place uuid.UUID, effect map[string]string) *audit.Entry {
	details := map[string]string{
		"workflowId": a.w.ID.String(), "runId": a.r.ID.String(), "step": a.step.ID, "kind": a.step.Kind, "place": place.String(),
	}
	maps.Copy(details, effect)
	return &audit.Entry{
		Action: audit.WorkflowStepActed, Target: target(a.r), Actor: actorID(a.w), Outcome: audit.OutcomeSuccess, Details: details,
	}
}

// place is the step's place: an id written in the definition, a place the
// engine produced ({{trigger.place}}), or the run's channel, which a
// person's workflow's run does not have.
func (s *Service) place(a act) (uuid.UUID, error) {
	if v, _ := a.step.Fields["place"].(string); v == "" {
		if a.r.ChannelID == (uuid.UUID{}) {
			return uuid.UUID{}, errNoPlace
		}
		return a.r.ChannelID, nil
	}
	return targetOf(a, "place")
}

// targetOf is the id a step's field names: one written in the definition,
// or one the engine produced and the run holds ({{trigger.author}}). Data
// never names a target (docs/explanation/workflows.md, "Data between steps"): the definition's
// check lets only such a whole reference stand in a target's field.
func targetOf(a act, field string) (uuid.UUID, error) {
	v, _ := a.step.Fields[field].(string)
	return uuid.Parse(resolved(a, v))
}

// resolved is a target's value: v itself, or the value of the whole
// reference v is.
func resolved(a act, v string) string {
	if ref, ok := strings.CutPrefix(v, "{{"); ok {
		return a.r.Data[strings.TrimSpace(strings.TrimSuffix(ref, "}}"))]
	}
	return v
}

// thread is the root of the thread a post goes to: the one a copied
// webhook's old URL named (leadRoot), none, the trigger's
// message's thread where the post goes to that message's place (beside:
// none for a message at the top, as an outgoing webhook answered), or one
// thread of the run per place (the default), started by its first post.
func (s *Service) thread(a act, place uuid.UUID) (uuid.UUID, error) {
	if root, ok := leadRoot(a); ok {
		return root, nil
	}
	switch threadMode(a.step) {
	case "none":
		return uuid.UUID{}, nil
	case "trigger", "beside":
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
		if threadMode(a.step) == "beside" {
			return m.ThreadRootID, nil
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
		t, _ := definition.TypeOf(types, ref)
		switch t {
		case definition.ValuePerson:
			return "<@" + v + ">", true, nil
		case definition.ValueText, definition.ValueChoice:
			return mentions.Escape(v), true, nil
		}
		return v, true, nil
	}
}

// resolver reads a reference of the run: a value it holds, or a
// message's text, read now as the owner through chat (docs/explanation/workflows.md,
// "Messages are read, not copied"): an edited text is the new one, a
// deleted one is gone. Only a text the trigger or step declares is read
// so (readsText).
func (s *Service) resolver(a act) engine.Resolve {
	types := s.types(a.prog)
	return func(ref string) (string, bool, error) {
		if v, ok := a.r.Data[ref]; ok {
			return v, true, nil
		}
		prefix, ok := readsText(types, ref)
		if !ok {
			return "", false, nil
		}
		// An entry's text is its own, not its message's.
		if text, named, err := s.entryText(a, prefix); named {
			return text, text != "", err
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

// readsText is what ref names the text of (its prefix), when that is a
// message or an entry the engine wrote into the run: a result the kind
// declares, never a name under an open one (definition.Kind.Open), whose
// ids an outside service chose. Such an id would have it pick which
// message of the owner the workflow reads.
func readsText(types map[string]definition.ValueType, ref string) (string, bool) {
	prefix, ok := strings.CutSuffix(ref, ".text")
	return prefix, ok && types[ref] == definition.ValueText
}

// types are the value types of the references a program's trigger and
// steps give, the names from outside by their prefix
// (definition.TypeOf).
func (s *Service) types(prog engine.Program) map[string]definition.ValueType {
	out := map[string]definition.ValueType{}
	for _, k := range definition.Triggers {
		if k.Name == prog.TriggerKind() {
			maps.Copy(out, definition.Results("trigger.", k))
		}
	}
	for id, kind := range prog.StepKinds() {
		for _, k := range definition.Steps {
			if k.Name == kind {
				maps.Copy(out, definition.Results("steps."+id+".", k))
			}
		}
	}
	return out
}
