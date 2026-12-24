// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Connectors makes a step's call of a connector's tool; the connectors
// module answers it, which holds the connections and says what a call
// needs a yes for.
type Connectors interface {
	StartCall(ctx context.Context, in connectors.NewCall) error
	CallOf(ctx context.Context, id uuid.UUID) (connectors.Call, error)
	AllowCall(ctx context.Context, id uuid.UUID, digest string, guests bool) error
	EndCall(ctx context.Context, id uuid.UUID) error
	TitleOf(ctx context.Context, serverID uuid.UUID) (string, error)
}

// Trust is the organization's trust policy (module.Trust).
type Trust interface {
	StandingYes(ctx context.Context, group string, recipients []string) (bool, error)
}

// askedKey is the name under which a run keeps which message of a
// connector step shows which question (askedValue), until the step ends.
func askedKey(stepID string) string { return "run.asked." + stepID }

func askedValue(message uuid.UUID, digest string) string { return message.String() + " " + digest }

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
	out.dropped = []string{askedKey(a.step.ID)}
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
			values:  definition.OpenValues("steps."+a.step.ID+".answer", []byte(c.Answer)),
			dropped: []string{askedKey(a.step.ID)}, acted: acted(a, a.r.ChannelID, map[string]string{"callId": c.ID.String()}),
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

// guestsIn reports whether a guest is in the channel, where only the
// channel's own connections work.
func (s *Service) guestsIn(ctx context.Context, channelID uuid.UUID) (bool, error) {
	if channelID == (uuid.UUID{}) {
		return false, nil
	}
	members, err := s.p.Chat.MemberIDs(ctx, channelID)
	if err != nil {
		return false, err
	}
	guests, err := s.p.Accounts.Guests(ctx, members)
	return len(guests) > 0, err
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

// asksNow reports whether the run knows that a.question asks; one of an
// earlier attempt or round of the step does not count.
func asksNow(a act) bool {
	message, _, _ := strings.Cut(a.r.Data[askedKey(a.step.ID)], " ")
	return message != "" && message == a.question.String()
}

// askForCall asks whose yes counts (Definitions.Confirmer, who may still
// confirm, before the question as when its answer counts) for this call,
// in the step's place, with its tool, its input as it goes out and whom it
// reaches. The yes holds for what the message showed: a call that asks
// something else by then fails the step, as a no and no answer do. Each
// person has a message of their own, so once another's yes counts (they
// enabled the version since) the last one's closes and they are asked.
func (s *Service) askForCall(ctx context.Context, a act, c connectors.Call) (bool, outcome, error) {
	failed := outcome{failed: workflows.ErrorStepFailed}
	who, err := s.p.Definitions.Confirmer(ctx, a.w, a.r.Version)
	if err != nil {
		return false, outcome{}, err
	}
	if who == (uuid.UUID{}) {
		return false, failed, nil
	}
	a.question = questionID(a, who)
	asked := askedValue(a.question, c.Digest)
	if asksNow(a) && a.r.Data[askedKey(a.step.ID)] != asked {
		return false, failed, nil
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
		out.values[askedKey(a.step.ID)] = asked
		// Whose yes counts may change without an event that wakes the run.
		if soon := a.now.Add(callRecheck); soon.Before(out.waitUntil) {
			out.waitUntil = soon
		}
		return false, out, nil
	}
	yes := len(page.Items) > 0 && page.Items[0].UserID == who && page.Items[0].Action == "a1"
	return yes, failed, nil
}

// questionID is the message that asks who for the step's call.
func questionID(a act, who uuid.UUID) uuid.UUID {
	return notify.DerivedID(a.claim.EffectID, "workflows.callQuestion", who)
}

// postQuestion posts a.question for who, closing the one another person was
// asked with. It waits for who before its answers are read, so one given
// meanwhile wakes the run (Answered finds the step by whom it waits for).
func (s *Service) postQuestion(ctx context.Context, a act, c connectors.Call, who uuid.UUID) (posted, []uuid.UUID, *outcome, error) {
	language, err := s.p.Accounts.LanguageOf(ctx, who)
	if err != nil {
		return posted{}, nil, nil, err
	}
	question, err := s.callQuestion(ctx, language, c)
	if err != nil {
		return posted{}, nil, nil, err
	}
	if utf8.RuneCountInString(question) > chat.MaxMarkdown {
		return posted{}, nil, &outcome{failed: workflows.ErrorInputTooLong}, nil
	}
	a.step.Fields = maps.Clone(a.step.Fields)
	a.step.Fields["people"] = []any{who.String()}
	a.step.Fields["actions"] = []any{allowLine.Say(language, ""), refuseLine.Say(language, "")}
	_, able, lost, err := s.askable(ctx, a)
	if err != nil || lost != nil {
		return posted{}, nil, lost, err
	}
	p, lost, err := s.postText(ctx, a, func() (string, error) { return question, nil }, func(m *chat.NewMessage) {
		m.Interaction = &chat.NewInteraction{UI: ButtonRow(actionsOf(a)), People: []uuid.UUID{who}}
	})
	if err != nil || lost != nil {
		return posted{}, nil, lost, err
	}
	if asksNow(a) {
		return p, able, nil, nil
	}
	before, err := s.p.Store.Questions(ctx, a.r.ID, a.claim.EffectID)
	if err != nil {
		return posted{}, nil, nil, err
	}
	for _, id := range before {
		if id == p.m.ID {
			continue
		}
		if _, err := s.p.Chat.UpdateInteraction(p.as, id, chat.InteractionChange{Close: true}); err != nil && !Refused(err) {
			return posted{}, nil, nil, err
		}
	}
	if err := s.unask(ctx, a, p.m.ID); err != nil {
		return posted{}, nil, nil, err
	}
	return p, able, nil, s.p.Store.SetAsked(ctx, askedFor(a, p), able)
}

// What the message that asks for a call says, in the language of whoever
// is asked.
var (
	callLine = notify.Line{
		"en": "May this workflow call the tool %s of %s?",
		"de": "Darf dieser Workflow das Werkzeug %s von %s aufrufen?",
		"es": "¿Puede este flujo de trabajo llamar a la herramienta %s de %s?",
	}
	accountLine = notify.Line{"en": "With the account: %s", "de": "Mit dem Konto: %s", "es": "Con la cuenta: %s"}
	reachesLine = notify.Line{"en": "It reaches: %s", "de": "Es erreicht: %s", "es": "Llega a: %s"}
	allowLine   = notify.Line{"en": "Allow", "de": "Erlauben", "es": "Permitir"}
	refuseLine  = notify.Line{"en": "Refuse", "de": "Ablehnen", "es": "Rechazar"}
)

// callQuestion is the message that asks for c. Its values are JSON in a
// code block with every < and > escaped, so none ends the block, mentions
// anyone or looks like a part of the question; characters that show as
// nothing or turn text around show by their code point.
func (s *Service) callQuestion(ctx context.Context, language string, c connectors.Call) (string, error) {
	title, err := s.p.Connectors.TitleOf(ctx, c.ServerID)
	if err != nil {
		return "", err
	}
	input, err := json.Marshal(c.Input, json.Deterministic(true), jsontext.WithIndent("  "), jsontext.EscapeForHTML(true))
	if err != nil {
		return "", err
	}
	text := fmt.Sprintf(callLine.Say(language, ""), codeSpan(c.Tool), codeSpan(title)) + "\n\n```json\n" + module.Revealed(string(input)) + "\n```"
	if c.Account != "" {
		text += "\n\n" + fmt.Sprintf(accountLine.Say(language, ""), codeSpan(c.Account))
	}
	if len(c.Recipients) > 0 {
		text += "\n\n" + fmt.Sprintf(reachesLine.Say(language, ""), codeSpan(strings.Join(c.Recipients, ", ")))
	}
	return text, nil
}

// codeSpan is s as Markdown code of one line, whatever it holds, with
// hidden characters shown.
func codeSpan(s string) string {
	return "`" + strings.NewReplacer("`", "'", "\n", " ", "\r", " ", "<", "‹", ">", "›").Replace(module.Revealed(s)) + "`"
}
