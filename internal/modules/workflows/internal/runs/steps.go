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
	// question is the message that asks for the step's effect, where it is
	// not the effect itself (messageID).
	question uuid.UUID
	// top posts at the top of the place, whatever thread the step names.
	top bool
}

// messageID is the id of the message the step posts: its effect id, so a
// job that runs twice posts once.
func (a act) messageID() uuid.UUID { return cmp.Or(a.question, a.claim.EffectID) }

// act does a step. A step the owner may not do is an outcome that failed;
// an error is what may pass, which River retries.
func (s *Service) act(ctx context.Context, a act) (outcome, error) {
	switch a.step.Kind {
	case "wait":
		return s.wait(a), nil
	case "condition":
		return s.condition(a)
	}
	do, known := map[string]func(context.Context, act) (outcome, error){
		"parallel": s.parallel, "repeat": s.repeat, "start": s.startOther,
		"post": s.post, "tell": s.tell, "ask": s.ask, "poll": s.poll, "record": s.entry, "document": s.document, "dataset": s.dataSet,
		"remind": s.remind, "agent": s.assistant, "call": s.call, "connector": s.connector,
	}[a.step.Kind]
	if !known {
		return outcome{failed: workflows.ErrorUnavailable}, nil // a newer version's
	}
	return do(ctx, a)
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
	notePosted(ctx, a.step.Path, p.m)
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
	msg.ID, msg.Once = a.messageID(), onceOf(ctx, a.step.Path)
	if with != nil {
		with(&msg)
	}
	m, err := s.postOnce(as, a, place, msg)
	if errors.Is(err, chat.ErrAgentBusy) {
		return posted{place: place}, nil, err
	}
	if errors.Is(err, chat.ErrAgentNotAsked) {
		return posted{}, &outcome{failed: workflows.ErrorAgentNotMember, lost: true}, nil
	}
	if Refused(err) {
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

// ownerPosts is the step's place and a message there of text, once the
// owner may post it: the place is neither a direct conversation, of any
// size (but for a person's own workflow), nor encrypted, and chat lets the owner post there. Failed as
// placeLost when the owner may not, with the place, which the workflow's
// account then leaves. Every step that acts in a place checks it so.
func (s *Service) ownerPosts(a act, text func() (string, error)) (uuid.UUID, chat.NewMessage, *outcome, error) {
	place, err := s.place(a)
	if err != nil {
		return uuid.UUID{}, chat.NewMessage{}, &outcome{failed: workflows.ErrorStepFailed}, nil //nolint:nilerr // a place the engine cannot read fails the step
	}
	msg, failed, err := s.ownerPostsIn(a, place, text)
	return place, msg, failed, err
}

// ownerPostsIn is ownerPosts in a place the step found itself.
func (s *Service) ownerPostsIn(a act, place uuid.UUID, text func() (string, error)) (chat.NewMessage, *outcome, error) {
	if failed, err := s.ownerWorksIn(a, place); err != nil || failed != nil {
		return chat.NewMessage{}, failed, err
	}
	markdown, err := text()
	if err != nil {
		return chat.NewMessage{}, nil, err
	}
	root, err := s.thread(a, place)
	if err != nil {
		return chat.NewMessage{}, nil, err
	}
	return s.ownerCanPost(a, place, chat.NewMessage{Markdown: markdown, ThreadRootID: root})
}

// ownerMayPost is ownerPostsIn of the message msg as it is.
func (s *Service) ownerMayPost(a act, place uuid.UUID, msg chat.NewMessage) (chat.NewMessage, *outcome, error) {
	if failed, err := s.ownerWorksIn(a, place); err != nil || failed != nil {
		return msg, failed, err
	}
	return s.ownerCanPost(a, place, msg)
}

// ownerWorksIn fails a step in a place that is none for a or that the
// owner lost.
func (s *Service) ownerWorksIn(a act, place uuid.UUID) (*outcome, error) {
	c, err := s.p.Chat.Channel(a.owner, place)
	// A person's own workflow posts in their direct conversations too, as
	// they may (ADR 0037: an encrypted one alone is never a place).
	direct := err == nil && c.Kind == chat.KindDirect && !a.w.Personal()
	if Refused(err) || err == nil && (c.Encrypted || direct) {
		return placeLost(), nil
	}
	return nil, err
}

func placeLost() *outcome { return &outcome{failed: workflows.ErrorPlaceLost, lost: true} }

// ownerCanPost asks chat whether the owner may post msg in place, and gives
// it as they may: at the top where its thread's first message is gone,
// which any member may delete. One who may only reply has lost the thread
// then, not the place.
func (s *Service) ownerCanPost(a act, place uuid.UUID, msg chat.NewMessage) (chat.NewMessage, *outcome, error) {
	refused := placeLost()
	err := s.p.Chat.CanPost(a.owner, place, msg)
	if errors.Is(err, chat.ErrNoThread) {
		msg.ThreadRootID, refused = uuid.UUID{}, &outcome{failed: workflows.ErrorStepFailed}
		err = s.p.Chat.CanPost(a.owner, place, msg)
	}
	if Refused(err) {
		return msg, refused, nil
	}
	return msg, nil, err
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
// thread of the run per place (the default), started by its first post. The
// thread a command was typed in is the trigger's and the run's there.
func (s *Service) thread(a act, place uuid.UUID) (uuid.UUID, error) {
	if a.top {
		return uuid.UUID{}, nil
	}
	if root, ok := leadRoot(a); ok {
		return root, nil
	}
	switch threadMode(a.step) {
	case "none":
		return uuid.UUID{}, nil
	case "trigger", "beside":
		id, err := uuid.Parse(a.r.Data["trigger.message"])
		if err != nil || a.r.Data["trigger.place"] != place.String() {
			return commandRoot(a, place), nil //nolint:nilerr // a run without a trigger's message there posts in the place
		}
		m, err := s.p.Chat.Message(a.owner, id)
		if Refused(err) {
			return id, nil // no thread any more (ownerCanPost)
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
		return commandRoot(a, place), nil //nolint:nilerr // else the run's first post there starts its thread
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
	types := definition.TypesOf(a.prog.TriggerKind(), a.prog.StepKinds())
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
// so (definition.TextOf).
func (s *Service) resolver(a act) engine.Resolve {
	types := definition.TypesOf(a.prog.TriggerKind(), a.prog.StepKinds())
	return func(ref string) (string, bool, error) {
		if v, ok := a.r.Data[ref]; ok {
			return v, true, nil
		}
		prefix, ok := definition.TextOf(types, ref)
		if !ok {
			return "", false, nil
		}
		// An entry's text is its own, not its message's, a document's its title.
		if text, named, err := s.entryText(a, prefix); named {
			return text, text != "", err
		}
		if text, named, err := s.documentTitle(a, prefix); named {
			return text, text != "", err
		}
		id, err := uuid.Parse(a.r.Data[prefix+".message"])
		if err != nil {
			return "", false, nil //nolint:nilerr // no message, no text
		}
		m, err := s.p.Chat.Message(a.owner, id)
		if Refused(err) || err == nil && m.Deleted() {
			return "", false, nil
		}
		if err != nil {
			return "", false, err
		}
		bodies, err := s.p.Chat.Bodies(a.owner, m.ChannelID, []uuid.UUID{id})
		if Refused(err) {
			return "", false, nil
		}
		if err != nil {
			return "", false, err
		}
		v, ok := bodies[id]
		return v, ok, nil
	}
}
