// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package triggers

// The trigger form (docs/explanation/workflows.md, "Triggers"): the round
// keeps one form of each enabled workflow in its place, and each answer
// to it, or to a button a post step of the workflow posted, starts a run.

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// formPlace is one place a form trigger listens in.
type formPlace struct{ workflow, channel uuid.UUID }

// keepForms closes the forms nothing answers any more (their workflow
// changed, paused or went, or its label came off the channel), then posts
// those that are missing. Two rounds at once post and close the same
// message, whose id is stored before it is posted.
func (s *Service) keepForms(ctx context.Context, now time.Time) error {
	wanted, err := s.wantedForms(ctx)
	if err != nil {
		return err // closing on half a list would take forms that stand
	}
	var errs []error
	for after := (uuid.UUID{}); ; {
		forms, err := s.p.Store.Forms(ctx, after, maxPerRound)
		if err != nil {
			return errors.Join(append(errs, err)...)
		}
		for _, f := range forms {
			at := formPlace{f.WorkflowID, f.ChannelID}
			if w, ok := wanted[at]; !ok || w.Version != f.Version {
				errs = append(errs, s.runs.DropForm(ctx, f))
			} else if f.PosterID != (uuid.UUID{}) {
				delete(wanted, at) // it stands
			}
		}
		if len(forms) < maxPerRound {
			break
		}
		after = forms[len(forms)-1].MessageID
	}
	for at, w := range wanted {
		if err := s.postForm(ctx, w, at.channel, now); err != nil {
			errs = append(errs, fmt.Errorf("form of workflow %s: %w", w.ID, err))
		}
	}
	return errors.Join(errs...)
}

// wantedForms are the places every enabled form trigger keeps its form in
// now, with the workflow as it runs there.
func (s *Service) wantedForms(ctx context.Context) (map[formPlace]workflows.Workflow, error) {
	out := map[formPlace]workflows.Workflow{}
	pol, err := s.p.Definitions.Effective(ctx)
	if err != nil {
		return nil, err
	}
	for after := (uuid.UUID{}); ; {
		ws, err := s.p.Store.TriggeredEverywhere(ctx, "form", after, maxPerRound)
		if err != nil {
			return nil, err
		}
		for _, w := range ws {
			if w.Personal() && !pol.PersonWorkflows {
				continue
			}
			places, err := s.placesOf(ctx, w.Workflow)
			if err != nil {
				return nil, err
			}
			for _, channelID := range places {
				out[formPlace{w.ID, channelID}] = w.InChannel(channelID)
			}
		}
		if len(ws) < maxPerRound {
			return out, nil
		}
		after = ws[len(ws)-1].ID
	}
}

// placesOf are the places w's trigger listens in: the one it names or
// its own channel, or every channel a workspace workflow's label is on
// and where it did not pause.
func (s *Service) placesOf(ctx context.Context, w workflows.Workflow) ([]uuid.UUID, error) {
	if !w.Workspace() {
		prog, err := engine.Parse(w.Definition)
		if err != nil {
			return nil, nil //nolint:nilerr // a stored definition the engine cannot read listens nowhere
		}
		named, _ := prog.Trigger()["place"].(string)
		if id, err := uuid.Parse(named); err == nil {
			return []uuid.UUID{id}, nil
		}
		return []uuid.UUID{w.ChannelID}, nil
	}
	if s.p.Labels == nil {
		return nil, nil
	}
	labeled, err := s.p.Labels.Places(ctx, w.LabelID)
	if err != nil {
		return nil, err
	}
	var out []uuid.UUID
	for _, channelID := range labeled {
		paused, err := s.p.Store.PausedIn(ctx, w.ID, channelID)
		if err != nil {
			return nil, err
		}
		if !paused {
			out = append(out, channelID)
		}
	}
	return out, nil
}

// postForm posts w's form in channelID, as a post step posts: with the
// rights of the owner at this moment, by the workflow's account. An owner
// who may not post there pauses the workflow, as a step's would.
func (s *Service) postForm(ctx context.Context, w workflows.Workflow, channelID uuid.UUID, now time.Time) error {
	owner, ok, err := s.runs.ActsIn(ctx, w, channelID)
	if err != nil || !ok {
		return err
	}
	prog, err := engine.Parse(w.Definition)
	if err != nil {
		return nil //nolint:nilerr // as placesOf
	}
	text, err := s.formText(ctx, w, prog.Trigger())
	if err != nil {
		return err
	}
	msg := chat.NewMessage{Markdown: text, Interaction: &chat.NewInteraction{UI: formUI(prog.Trigger()), PerPerson: true}}
	if err := s.p.Chat.CanPost(owner, channelID, chat.NewMessage{Markdown: text}); err != nil {
		if runs.Refused(err) {
			return s.p.Definitions.Pause(ctx, w, workflows.ErrorPlaceLost, now)
		}
		return err
	}
	f, err := s.p.Store.OpenForm(ctx, workflows.Form{
		WorkflowID: w.ID, ChannelID: channelID, Version: w.Version, MessageID: uuid.NewV7(), CreatedAt: now,
	})
	if err != nil || f.Version != w.Version || f.PosterID != (uuid.UUID{}) {
		return err // another round changed it meanwhile
	}
	msg.ID = f.MessageID
	as, lost, err := s.postAs(ctx, owner, w, channelID, msg)
	if err != nil {
		return err
	}
	if lost != "" {
		return errors.Join(s.p.Store.DeleteForm(ctx, f.MessageID), s.p.Definitions.Pause(ctx, w, lost, now))
	}
	p, err := identity.PrincipalFrom(as)
	if err != nil {
		return err
	}
	return s.p.Store.FormPosted(ctx, f.MessageID, p.UserID)
}

// postAs posts msg for owner by w's account, whose context it returns, or
// says what w lost that it may not.
func (s *Service) postAs(
	ctx, owner context.Context, w workflows.Workflow, channelID uuid.UUID, msg chat.NewMessage,
) (as context.Context, lost string, err error) {
	as, lost, err = s.runs.PosterFor(ctx, owner, w, channelID, &msg)
	if err != nil || lost != "" {
		return nil, lost, err
	}
	_, err = s.p.Chat.Post(as, channelID, msg)
	if runs.Refused(err) {
		return nil, workflows.ErrorPlaceLost, nil
	}
	return as, "", err
}

// readersLine says under a form who reads its answers.
var readersLine = notify.Line{
	"en": "Whoever manages this workflow can read your answer, and its steps may pass it on.",
	"de": "Wer diesen Workflow verwaltet, kann Ihre Antwort lesen, und seine Schritte können sie weitergeben.",
	"es": "Quien gestiona este flujo de trabajo puede leer su respuesta, y sus pasos pueden transmitirla.",
}

// formText is the form's text and who reads the answers, in the language
// of whom the workflow acts for.
func (s *Service) formText(ctx context.Context, w workflows.Workflow, trigger map[string]any) (string, error) {
	text, _ := trigger["text"].(string)
	who, err := s.p.Definitions.Confirmer(ctx, w, w.Version)
	if err != nil {
		return "", err
	}
	language := ""
	if who != (uuid.UUID{}) {
		if language, err = s.p.Accounts.LanguageOf(ctx, who); err != nil {
			return "", err
		}
	}
	return strings.TrimSpace(text + "\n\n_" + readersLine.Say(language, "") + "_"), nil
}

// formUI is the trigger's form: a text field per question, in the order
// of their names, above its buttons.
func formUI(trigger map[string]any) rich.UI {
	labels, _ := trigger["buttons"].([]any)
	ui := runs.ButtonRow(labels)
	questions, _ := trigger["questions"].(map[string]any)
	if len(questions) == 0 {
		return ui
	}
	ui.Components[0].ID = "buttons"
	root := rich.Component{ID: "root", Component: rich.ComponentColumn}
	for i, name := range slices.Sorted(maps.Keys(questions)) {
		label, _ := questions[name].(string)
		id := fmt.Sprintf("q%d", i+1)
		root.Children = append(root.Children, id)
		ui.Components = append(ui.Components, rich.Component{ID: id, Component: rich.ComponentTextField, Label: label, Name: name, Multiline: true})
	}
	root.Children = append(root.Children, "buttons")
	ui.Components = append(ui.Components, root)
	return ui
}

// pressed is what an answer starts: the workflow as it runs in the
// place, the labels of the message's buttons, who posted it, and how deep
// the run is.
type pressed struct {
	w      workflows.Workflow
	labels []any
	poster uuid.UUID
	depth  int
}

// FormAnswered starts the run of the form trigger whose form, or whose
// workflow's post, messageID is, for the answer userID gave (chat's
// interaction.answered); once per message and person, however often the
// event comes. A press of what a run posted starts one deeper than that
// run (docs/explanation/workflows.md, "Loops"). Only a person's answer
// starts one.
func (s *Service) FormAnswered(ctx context.Context, messageID, userID uuid.UUID) error {
	at, ok, err := s.pressedAt(ctx, messageID)
	if err != nil || !ok {
		return err
	}
	if ok, err := s.activePerson(ctx, userID); err != nil || !ok {
		return err
	}
	as, ok, err := s.runs.Reading(ctx, at.poster)
	if err != nil || !ok {
		return err
	}
	m, err := s.p.Chat.Message(as, messageID)
	if runs.Refused(err) || err == nil && m.Deleted() {
		return nil
	}
	if err != nil {
		return err
	}
	if _, ok, err := s.runs.ActsIn(ctx, at.w, m.ChannelID); err != nil || !ok {
		return err
	}
	return s.startAnswered(ctx, as, at, m, userID)
}

// startAnswered starts the run at names for userID's answer to m, read
// with as.
func (s *Service) startAnswered(ctx, as context.Context, at pressed, m chat.MessageView, userID uuid.UUID) error {
	answer, ok, err := s.answerOf(as, m.ID, userID)
	if err != nil || !ok {
		return err
	}
	data := map[string]string{
		"trigger.person": userID.String(), "trigger.place": m.ChannelID.String(), "trigger.message": m.ID.String(),
		"trigger.action": runs.LabelOf(at.labels, answer.Action),
	}
	for name, v := range answer.Values {
		data["trigger.values."+name] = v.Text
	}
	_, err = s.runs.Begin(ctx, at.w, workflows.Started{
		Trigger: "form", TriggerKey: "form:" + m.ID.String() + ":" + userID.String(), Depth: at.depth, Data: data,
	})
	return err
}

// activePerson reports whether id is a person whose account is active.
func (s *Service) activePerson(ctx context.Context, id uuid.UUID) (bool, error) {
	kinds, err := s.p.Accounts.Kinds(ctx, []uuid.UUID{id})
	if err != nil || kinds[id] != identity.KindPerson {
		return false, err
	}
	return s.active(ctx, id)
}

// pressedAt is the workflow with a form trigger that messageID belongs
// to: its standing form at its current version, or a post of its runs.
func (s *Service) pressedAt(ctx context.Context, messageID uuid.UUID) (pressed, bool, error) {
	f, err := s.p.Store.FormOf(ctx, messageID)
	if err == nil {
		w, trigger, ok, err := s.formWorkflow(ctx, f.WorkflowID, f.ChannelID)
		labels, _ := trigger["buttons"].([]any)
		return pressed{w: w, labels: labels, poster: f.PosterID}, ok && w.Version == f.Version, err
	}
	if !errors.Is(err, workflows.ErrNotFound) {
		return pressed{}, false, err
	}
	ps, err := s.p.Store.StepOf(ctx, messageID)
	if errors.Is(err, workflows.ErrNotFound) || err == nil && ps.Kind != "post" {
		return pressed{}, false, nil
	}
	if err != nil {
		return pressed{}, false, err
	}
	w, _, ok, err := s.formWorkflow(ctx, ps.WorkflowID, ps.ChannelID)
	if err != nil || !ok {
		return pressed{}, false, err
	}
	// The labels are those of the version that posted it.
	def, err := s.p.Store.VersionOf(ctx, w.ID, ps.Version)
	if errors.Is(err, workflows.ErrNotFound) {
		return pressed{}, false, nil
	}
	if err != nil {
		return pressed{}, false, err
	}
	prog, err := engine.Parse(def)
	if err != nil {
		return pressed{}, false, nil //nolint:nilerr // a version the engine cannot read has no buttons
	}
	step, err := prog.Step(ps.Path)
	if err != nil {
		return pressed{}, false, nil //nolint:nilerr // as above
	}
	labels, _ := step.Fields["buttons"].([]any)
	return pressed{w: w, labels: labels, poster: runs.PosterID(w), depth: ps.Depth + 1}, true, nil
}

// formWorkflow is a workflow that acts in channelID now with a form
// trigger, and that trigger.
func (s *Service) formWorkflow(ctx context.Context, id, channelID uuid.UUID) (workflows.Workflow, map[string]any, bool, error) {
	w, err := s.p.Store.Workflow(ctx, id)
	if errors.Is(err, workflows.ErrNotFound) {
		return w, nil, false, nil
	}
	if err != nil {
		return w, nil, false, err
	}
	w = w.InChannel(channelID)
	prog, err := engine.Parse(w.Definition)
	if err != nil || prog.TriggerKind() != "form" || !w.Acts() {
		return w, nil, false, nil //nolint:nilerr // a workflow the engine cannot read starts nothing
	}
	if w.Workspace() {
		paused, err := s.p.Store.PausedIn(ctx, w.ID, channelID)
		if err != nil || paused {
			return w, nil, false, err
		}
	}
	return w, prog.Trigger(), true, nil
}

// answerOf is userID's answer to a message, read as who posted it.
// Answers page by account, so the page behind the id before userID's
// begins with it.
func (s *Service) answerOf(as context.Context, messageID, userID uuid.UUID) (chat.InteractionAnswer, bool, error) {
	before := userID
	for i := len(before) - 1; i >= 0; i-- {
		before[i]--
		if before[i] != 0xff {
			break
		}
	}
	page, err := s.p.Chat.InteractionAnswers(as, messageID, before, 1)
	if runs.Refused(err) || err == nil && (len(page.Items) == 0 || page.Items[0].UserID != userID) {
		return chat.InteractionAnswer{}, false, nil
	}
	if err != nil {
		return chat.InteractionAnswer{}, false, err
	}
	return page.Items[0], true, nil
}
