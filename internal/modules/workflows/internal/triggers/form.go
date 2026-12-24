// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package triggers

// The trigger form (docs/explanation/workflows.md, "Triggers"): each answer
// to the form a workflow keeps in its place (standingform.go), or to a
// button a post step of the workflow posted, starts a run.

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
)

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
