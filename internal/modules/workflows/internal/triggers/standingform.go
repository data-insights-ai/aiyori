// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package triggers

// The forms the trigger form keeps standing: the round posts one for each
// enabled workflow in each of its places and closes those nothing answers
// any more. form.go hears the answers.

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
// those that are missing, whose message retention removed among them. Two rounds at once post and close the same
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
		errs = append(errs, s.checkForms(ctx, forms, wanted, now))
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

// checkForms closes those of forms nothing answers any more and takes off
// wanted those that stand, asking chat once about their messages.
func (s *Service) checkForms(ctx context.Context, forms []workflows.Form, wanted map[formPlace]workflows.Workflow, now time.Time) error {
	var errs []error
	var posted []workflows.Form
	var ids []uuid.UUID
	for _, f := range forms {
		if w, ok := wanted[formPlace{f.WorkflowID, f.ChannelID}]; !ok || w.Version != f.Version {
			errs = append(errs, s.runs.DropForm(ctx, f))
		} else if f.PosterID != (uuid.UUID{}) {
			posted, ids = append(posted, f), append(ids, f.MessageID)
		}
	}
	if len(posted) == 0 {
		return errors.Join(errs...)
	}
	deletions, err := s.p.Chat.Deletions(ctx, ids)
	errs = append(errs, err)
	for _, f := range posted {
		at := formPlace{f.WorkflowID, f.ChannelID}
		deleted, stored := deletions[f.MessageID]
		if err == nil && !stored {
			errs = append(errs, s.p.Store.DeleteForm(ctx, f.MessageID))
			continue // retention removed it: it is posted anew
		}
		if deleted {
			errs = append(errs, s.formDeleted(ctx, wanted[at], f, now))
		}
		delete(wanted, at)
	}
	return errors.Join(errs...)
}

// formDeleted pauses w, whose form f a person deleted. The form is
// forgotten only then, or the next round would post it again.
func (s *Service) formDeleted(ctx context.Context, w workflows.Workflow, f workflows.Form, now time.Time) error {
	if err := s.p.Definitions.Pause(ctx, w, workflows.ErrorFormDeleted, now); err != nil {
		return err
	}
	return s.p.Store.DeleteForm(ctx, f.MessageID)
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
