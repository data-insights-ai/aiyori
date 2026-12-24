// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/callquestion"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Trust is the organization's trust policy (module.Trust).
type Trust interface {
	StandingYes(ctx context.Context, group string, recipients []string) (bool, error)
}

// connector calls the tool the step names and waits without a process:
// connectors' connector_call.settled wakes it. The call's id is the step's
// effect id, so a job that runs twice calls once. A tool that writes needs
// a yes (docs/explanation/workflows.md, "Autonomy"): the standing one of
// whoever confirmed the version in a browser session, where the trust
// policy allows it, else their answer to a message that shows the call.
func (s *Service) connector(ctx context.Context, a act) (outcome, error) {
	out, err := s.callTool(ctx, a)
	if err != nil || out.failed == "" && !out.superseded {
		return out, err
	}
	// Nothing waits for the call or the answer to its question any more.
	if err := s.closeForm(ctx, a.w, a.r.ID, a.claim); err != nil {
		return outcome{}, err
	}
	if err := s.unask(ctx, a, uuid.UUID{}); err != nil {
		return outcome{}, err
	}
	return out, nil
}

// unask has nobody wait for the questions of the step's call any more, but
// for the message keep.
func (s *Service) unask(ctx context.Context, a act, keep uuid.UUID) error {
	questions, err := s.p.Store.Questions(ctx, a.r.ID, a.claim.EffectID)
	if err != nil {
		return err
	}
	for _, id := range questions {
		if id == keep {
			continue
		}
		if err := s.p.Store.SetAsked(ctx, workflows.Asked{MessageID: id, RunID: a.r.ID, EffectID: a.claim.EffectID}, nil); err != nil {
			return err
		}
	}
	return nil
}

// endCall empties the call of a connector step that ended with a move of
// its run, which holds its answer now. One whose results the run could not
// hold (Acted) keeps them for a retry. What fails here connectors' purge
// makes good.
func (s *Service) endCall(ctx context.Context, r workflows.Run, st workflows.StepRun) {
	if st.Kind != "connector" || st.Acted() || s.p.Connectors == nil {
		return
	}
	if err := s.p.Connectors.EndCall(ctx, st.EffectID); err != nil {
		s.p.Logger.LogAttrs(ctx, slog.LevelWarn, "workflows: a connector call could not be emptied",
			slog.String("run", r.ID.String()), slog.Any("error", err))
	}
}

func (s *Service) callTool(ctx context.Context, a act) (outcome, error) {
	if s.p.Connectors == nil {
		return outcome{failed: workflows.ErrorUnavailable}, nil
	}
	c, err := s.p.Connectors.CallOf(ctx, a.claim.EffectID)
	if errors.Is(err, connectors.ErrNotFound) {
		if err := s.startCall(ctx, a); err != nil {
			return connectorRefused(err)
		}
		c, err = s.p.Connectors.CallOf(ctx, a.claim.EffectID)
	}
	if err != nil {
		return outcome{}, err
	}
	if c.State == connectors.CallAsks {
		yes, out, err := s.approved(ctx, a, c)
		if err != nil || !yes {
			return out, err
		}
		if c, err = s.allow(ctx, a, c); err != nil {
			return outcome{}, err
		}
	}
	switch c.State {
	case connectors.CallSucceeded:
		if c.Ended {
			return outcome{failed: workflows.ErrorStepFailed}, nil // its answer is gone
		}
		return outcome{
			values: definition.OpenValues("steps."+a.step.ID+".answer", []byte(c.Answer)),
			acted:  acted(a, a.r.ChannelID, map[string]string{"callId": c.ID.String()}),
		}, nil
	case connectors.CallFailed:
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	if c.State == connectors.CallAsks {
		// It asks something else by now, told before this step waited.
		return outcome{waitUntil: a.now.Add(time.Minute)}, nil
	}
	return outcome{waitUntil: a.now.Add(callRecheck)}, nil
}

// allow gives c the yes to what it asked and is c as it then stands.
func (s *Service) allow(ctx context.Context, a act, c connectors.Call) (connectors.Call, error) {
	guests, err := s.guestsIn(ctx, a.r.ChannelID)
	if err != nil {
		return connectors.Call{}, err
	}
	if err := s.p.Connectors.AllowCall(ctx, c.ID, c.Digest, guests); err != nil {
		return connectors.Call{}, err
	}
	return s.p.Connectors.CallOf(ctx, c.ID)
}

// connectorRefused fails the step for a call it may not make (a connector
// that is gone, an input too large, demo mode); any other error may pass.
func connectorRefused(err error) (outcome, error) {
	if errors.Is(err, connectors.ErrNotFound) || errors.Is(err, connectors.ErrInvalidInput) || errors.Is(err, connectors.ErrForbidden) {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	return outcome{}, err
}

// startCall hands connectors the step's call: with the channel's
// connectors, or for a person's own workflow with theirs, as deep as the
// run, naming the inputs that hold data and whose words they may be.
func (s *Service) startCall(ctx context.Context, a act) error {
	server, err := targetOf(a, "connectorId")
	if err != nil {
		return connectors.ErrNotFound
	}
	in := connectors.NewCall{
		ID: a.claim.EffectID, WorkflowID: a.w.ID, ServerID: server, Input: map[string]string{}, ChannelID: a.r.ChannelID, Depth: a.r.Depth,
	}
	in.Tool, _ = a.step.Fields["tool"].(string)
	if a.w.Personal() {
		in.ChannelID, in.PersonID = uuid.UUID{}, a.w.OwnerID
	}
	var refs []string
	inputs, _ := a.step.Fields["input"].(map[string]any)
	resolve := s.resolver(a)
	for name, v := range inputs {
		text, _ := v.(string)
		if in.Input[name], err = engine.Fill(text, resolve); err != nil {
			return err
		}
		if of := definition.References(text); len(of) > 0 {
			in.Filled = append(in.Filled, name)
			refs = append(refs, of...)
		}
	}
	if len(refs) > 0 {
		authors, err := s.authors(a, refs)
		if err != nil {
			return err
		}
		for _, v := range a.r.HandOn(strings.Join(refs, " "), false, authors...) {
			if id, err := uuid.Parse(v); err == nil {
				in.People = append(in.People, id)
			}
		}
	}
	if in.Guests, err = s.guestsIn(ctx, in.ChannelID); err != nil {
		return err
	}
	return s.p.Connectors.StartCall(ctx, in)
}

// approved reports whether the call that asks has its yes; without one
// the outcome says how the step goes on. The standing yes is the
// version's confirmation, which a guarded call never has, nor one a
// message asks for already.
func (s *Service) approved(ctx context.Context, a act, c connectors.Call) (bool, outcome, error) {
	asked, err := s.p.Store.Questions(ctx, a.r.ID, a.claim.EffectID)
	if err != nil {
		return false, outcome{}, err
	}
	if !c.Guarded && len(asked) == 0 {
		standing, err := s.p.Trust.StandingYes(ctx, c.Group, c.Recipients)
		if err != nil {
			return false, outcome{}, err
		}
		if standing {
			waits, err := s.unconfirmed(ctx, a)
			return waits == nil && err == nil, deref(waits), err
		}
	}
	return s.askForCall(ctx, a, c)
}

// askForCall asks whose yes counts (Definitions.Confirmer, who may still
// confirm, before the question as when its answer counts) for this call,
// in the step's place, with its tool, its input as it goes out and whom it
// reaches; a no and no answer fail the step. The message is of this
// question to this person (questionID): once the call asks something else,
// or another's yes counts (they enabled the version since), its buttons
// close, no answer to it counts, and a new one asks.
func (s *Service) askForCall(ctx context.Context, a act, c connectors.Call) (bool, outcome, error) {
	failed := outcome{failed: workflows.ErrorStepFailed}
	who, err := s.p.Definitions.Confirmer(ctx, a.w, a.r.Version)
	if err != nil {
		return false, outcome{}, err
	}
	if who == (uuid.UUID{}) {
		return false, failed, nil
	}
	if a.question, err = s.openQuestion(a, c.Digest, who); err != nil {
		return false, outcome{}, err
	}
	p, able, lost, err := s.postQuestion(ctx, a, c, who)
	if err != nil || lost != nil {
		return false, deref(lost), err
	}
	page, err := s.p.Chat.InteractionAnswers(p.as, p.m.ID, uuid.UUID{}, maxAnswers)
	if Refused(err) {
		return false, failed, nil
	}
	if err != nil {
		return false, outcome{}, err
	}
	out, err := s.settleAsk(ctx, a, p, able, page.Items)
	if err != nil || out.failed != "" {
		return false, out, err
	}
	if !out.waitUntil.IsZero() {
		out.waitUntil, err = s.lookAgain(ctx, a, c, out.waitUntil)
		return false, out, err
	}
	yes := len(page.Items) > 0 && page.Items[0].UserID == who && page.Items[0].Action == "a1"
	return yes, failed, nil
}

// lookAgain is when a step that waits for a yes to c looks again: whose
// yes counts may change without an event that wakes the run, and a call
// that asks something else by now, told to another job, closed that
// question here.
func (s *Service) lookAgain(ctx context.Context, a act, c connectors.Call, until time.Time) (time.Time, error) {
	now, err := s.p.Connectors.CallOf(ctx, c.ID)
	if err != nil {
		return time.Time{}, err
	}
	soon := a.now.Add(callRecheck)
	if now.Digest != c.Digest {
		soon = a.now.Add(time.Minute)
	}
	if soon.Before(until) {
		return soon, nil
	}
	return until, nil
}

// openQuestion is the message that asks who for the step's call as digest
// says it: the first of its ids whose message is not closed without an
// answer, as one is that another question, or another owner's, replaced
// and that is asked again. An answer thus counts for what its message
// showed, whatever a job kept or lost: only the same question has the
// same ids.
func (s *Service) openQuestion(a act, digest string, who uuid.UUID) (uuid.UUID, error) {
	for n := 0; ; n++ {
		id := notify.DerivedID(a.claim.EffectID, fmt.Sprintf("workflows.callQuestion:%s:%d", digest, n), who)
		m, err := s.p.Chat.Message(a.owner, id)
		if Refused(err) {
			return id, nil // not asked yet
		}
		if err != nil {
			return uuid.UUID{}, err
		}
		if m.Interaction == nil || !m.Interaction.Closed() || m.Interaction.Answers.Count > 0 {
			return id, nil
		}
	}
}

// postQuestion posts a.question for who, closing the ones asked before it.
// The run knows of it first, so a job lost right after leaves no buttons a
// cancel does not find, and an answer given at once wakes it (Answered
// finds the step by whom it waits for).
func (s *Service) postQuestion(ctx context.Context, a act, c connectors.Call, who uuid.UUID) (posted, []uuid.UUID, *outcome, error) {
	question, language, lost, err := s.questionText(ctx, a, c, who)
	if err != nil || lost != nil {
		return posted{}, nil, lost, err
	}
	if utf8.RuneCountInString(question) > chat.MaxMarkdown {
		return posted{}, nil, &outcome{failed: workflows.ErrorInputTooLong}, nil
	}
	a.step.Fields = maps.Clone(a.step.Fields)
	a.step.Fields["people"] = []any{who.String()}
	a.step.Fields["actions"] = callquestion.Actions(language)
	_, able, lost, err := s.askable(ctx, a)
	if err != nil || lost != nil {
		return posted{}, nil, lost, err
	}
	before, err := s.p.Store.Questions(ctx, a.r.ID, a.claim.EffectID)
	if err != nil {
		return posted{}, nil, nil, err
	}
	if !slices.Contains(before, a.question) {
		if err := s.noteQuestion(ctx, a, able); err != nil {
			return posted{}, nil, nil, err
		}
	}
	p, lost, err := s.postText(ctx, a, func() (string, error) { return question, nil }, func(m *chat.NewMessage) {
		m.Interaction = &chat.NewInteraction{UI: ButtonRow(actionsOf(a)), People: []uuid.UUID{who}}
	})
	if err != nil || lost != nil {
		return posted{}, nil, lost, err
	}
	return p, able, nil, s.closeOthers(ctx, a, p, before)
}

// questionText asks who for the call c, in their language, which it
// returns too. Where not everyone in the step's place may read what the
// run holds it names no value: who reads them in the run, and the step
// fails for one who may not, rather than ask for a blind yes.
func (s *Service) questionText(ctx context.Context, a act, c connectors.Call, who uuid.UUID) (question, language string, lost *outcome, err error) {
	place, err := s.place(a)
	if err != nil {
		return "", "", &outcome{failed: workflows.ErrorStepFailed}, nil //nolint:nilerr // a place the engine cannot read fails the step
	}
	if language, err = s.p.Accounts.LanguageOf(ctx, who); err != nil {
		return "", "", nil, err
	}
	title, err := s.p.Connectors.TitleOf(ctx, c.ServerID)
	if err != nil {
		return "", "", nil, err
	}
	shown, err := s.ShownIn(ctx, a.r, place)
	if err != nil {
		return "", "", nil, err
	}
	if shown {
		question, err = callquestion.Text(language, title, c)
		return question, language, nil, err
	}
	if sees, err := s.seesRun(ctx, who, a.r.ID); err != nil || !sees {
		return "", "", &outcome{failed: workflows.ErrorInputRestricted}, err
	}
	return callquestion.Restricted(language, title, c, callquestion.RunLink(s.p.Public, a.r)), language, nil, nil
}

// closeOthers closes the questions asked before p, the step's open one.
func (s *Service) closeOthers(ctx context.Context, a act, p posted, before []uuid.UUID) error {
	for _, id := range before {
		if id == p.m.ID {
			continue
		}
		if _, err := s.p.Chat.UpdateInteraction(p.as, id, chat.InteractionChange{Close: true}); err != nil && !Refused(err) {
			return err
		}
	}
	if slices.Contains(before, p.m.ID) && len(before) == 1 {
		return nil
	}
	return s.unask(ctx, a, p.m.ID)
}

// noteQuestion keeps that a.question, which is about to be posted, waits
// for people.
func (s *Service) noteQuestion(ctx context.Context, a act, people []uuid.UUID) error {
	place, err := s.place(a)
	if err != nil {
		return err
	}
	root, err := s.thread(a, place)
	if err != nil {
		return err
	}
	m := chat.MessageView{ID: a.question, ThreadRootID: root}
	return s.p.Store.SetAsked(ctx, askedFor(a, posted{place: place, m: m}), people)
}
