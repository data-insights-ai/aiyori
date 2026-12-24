// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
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
	TitleOf(ctx context.Context, serverID uuid.UUID) (string, error)
}

// Trust is the organization's trust policy (module.Trust).
type Trust interface {
	StandingYes(ctx context.Context, group string, recipients []string) (bool, error)
}

// askedKey is the name under which a run keeps the question (its digest)
// that a connector step's message shows.
func askedKey(stepID string) string { return "run.asked." + stepID }

// connector calls the tool the step names and waits without a process:
// connectors' connector_call.settled wakes it. The call's id is the step's
// effect id, so a job that runs twice calls once. A tool that writes needs
// a yes (docs/explanation/workflows.md, "Autonomy"): the standing one of
// whoever confirmed the version in a browser session, where the trust
// policy allows it, else their answer to a message that shows the call.
func (s *Service) connector(ctx context.Context, a act) (outcome, error) {
	out, err := s.callTool(ctx, a)
	if err != nil || out.failed == "" {
		return out, err
	}
	if a.r.Data[askedKey(a.step.ID)] != "" {
		// Nothing waits for the answer to its question any more.
		if err := s.closeForm(ctx, a.w, a.r.ID, a.claim); err != nil {
			return outcome{}, err
		}
		if err := s.p.Store.SetAsked(ctx, workflows.Asked{MessageID: a.claim.EffectID, RunID: a.r.ID}, nil); err != nil {
			return outcome{}, err
		}
	}
	return out, nil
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
		guests, err := s.guestsIn(ctx, a.r.ChannelID)
		if err != nil {
			return outcome{}, err
		}
		if err := s.p.Connectors.AllowCall(ctx, c.ID, c.Digest, guests); err != nil {
			return outcome{}, err
		}
		if c, err = s.p.Connectors.CallOf(ctx, c.ID); err != nil {
			return outcome{}, err
		}
	}
	switch c.State {
	case connectors.CallSucceeded:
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
	in := connectors.NewCall{ID: a.claim.EffectID, ServerID: server, Input: map[string]string{}, ChannelID: a.r.ChannelID, Depth: a.r.Depth}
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
// version's confirmation, which a guarded call never has.
func (s *Service) approved(ctx context.Context, a act, c connectors.Call) (bool, outcome, error) {
	if !c.Guarded && a.r.Data[askedKey(a.step.ID)] == "" {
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

// askForCall asks whose yes counts (Definitions.Confirmer) for this call,
// in the step's place, with its tool, its input as it goes out and whom it
// reaches. The yes holds for what the message showed: a call that asks
// something else by then fails the step, as a no and no answer do.
func (s *Service) askForCall(ctx context.Context, a act, c connectors.Call) (bool, outcome, error) {
	failed := outcome{failed: workflows.ErrorStepFailed}
	key := askedKey(a.step.ID)
	if shown := cmp.Or(a.r.Data[key], c.Digest); shown != c.Digest {
		return false, failed, nil
	}
	who, err := s.p.Definitions.Confirmer(ctx, a.w, a.r.Version)
	if err != nil {
		return false, outcome{}, err
	}
	if who == (uuid.UUID{}) {
		return false, failed, nil
	}
	language, err := s.p.Accounts.LanguageOf(ctx, who)
	if err != nil {
		return false, outcome{}, err
	}
	text := func() (string, error) { return s.callQuestion(ctx, language, c) }
	a.step.Fields = maps.Clone(a.step.Fields)
	a.step.Fields["people"] = []any{who.String()}
	a.step.Fields["actions"] = []any{allowLine.Say(language, ""), refuseLine.Say(language, "")}
	_, able, lost, err := s.askable(ctx, a)
	if err != nil || lost != nil {
		return false, deref(lost), err
	}
	p, lost, err := s.postText(ctx, a, text, func(m *chat.NewMessage) {
		m.Interaction = &chat.NewInteraction{UI: ButtonRow(actionsOf(a)), People: []uuid.UUID{who}}
	})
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
		out.values[key] = c.Digest
		return false, out, nil
	}
	return len(page.Items) > 0 && page.Items[0].Action == "a1", failed, nil
}

// What the message that asks for a call says, in the language of whoever
// is asked.
var (
	callLine = notify.Line{
		"en": "May this workflow call the tool %s of %s?",
		"de": "Darf dieser Workflow das Werkzeug %s von %s aufrufen?",
		"es": "¿Puede este flujo de trabajo llamar a la herramienta %s de %s?",
	}
	reachesLine = notify.Line{"en": "It reaches: %s", "de": "Es erreicht: %s", "es": "Llega a: %s"}
	allowLine   = notify.Line{"en": "Allow", "de": "Erlauben", "es": "Permitir"}
	refuseLine  = notify.Line{"en": "Refuse", "de": "Ablehnen", "es": "Rechazar"}
)

// callQuestion is the message that asks for c. Its values are JSON in a
// code block with every < and > escaped, so none ends the block, mentions
// anyone or looks like a part of the question.
func (s *Service) callQuestion(ctx context.Context, language string, c connectors.Call) (string, error) {
	title, err := s.p.Connectors.TitleOf(ctx, c.ServerID)
	if err != nil {
		return "", err
	}
	input, err := json.Marshal(c.Input, json.Deterministic(true), jsontext.WithIndent("  "), jsontext.EscapeForHTML(true))
	if err != nil {
		return "", err
	}
	text := fmt.Sprintf(callLine.Say(language, ""), codeSpan(c.Tool), codeSpan(title)) + "\n\n```json\n" + string(input) + "\n```"
	if len(c.Recipients) > 0 {
		text += "\n\n" + fmt.Sprintf(reachesLine.Say(language, ""), codeSpan(strings.Join(c.Recipients, ", ")))
	}
	return text, nil
}

// codeSpan is s as Markdown code of one line, whatever it holds.
func codeSpan(s string) string {
	return "`" + strings.NewReplacer("`", "'", "\n", " ", "\r", " ", "<", "‹", ">", "›").Replace(s) + "`"
}
