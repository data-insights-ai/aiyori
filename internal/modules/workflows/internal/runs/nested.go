// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
)

// parallel starts the step's branches, each a position of the run at its
// first step, and holds the run's own position there until they join: all
// of them ended, any one, or n (docs/explanation/workflows.md, "Steps"). The join cancels the
// branches still open, with the branches inside them, and closes their
// forms; it gives the numbers of the branches that ended, from one.
func (s *Service) parallel(ctx context.Context, a act) (outcome, error) {
	branches := a.prog.Branches(a.step.Path)
	if len(branches) == 0 {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	if _, started := a.r.Data[workflows.BranchKey(branches[0])]; !started {
		values := make(map[string]string, len(branches))
		for _, b := range branches {
			values[workflows.BranchKey(b)] = a.prog.FirstOf(b)
		}
		return outcome{values: values, hold: true, spawned: true}, nil
	}
	var ended []string
	for i, b := range branches {
		if a.r.Data[workflows.BranchKey(b)] == workflows.BranchEnded {
			ended = append(ended, strconv.Itoa(i+1))
		}
	}
	if !engine.Joined(a.step.Fields, len(ended), len(branches)) {
		return outcome{hold: true}, nil
	}
	canceled, err := s.cancelBranches(ctx, a)
	if err != nil {
		return outcome{}, err
	}
	key := "steps." + a.step.ID + "."
	return outcome{
		values:  map[string]string{key + "ended": strings.Join(ended, ","), key + "endedCount": strconv.Itoa(len(ended))},
		ended:   canceled,
		dropped: branchKeys(a.r.Data, a.step.Path+"/branches/"),
	}, nil
}

// branchKeys are the names of the run's data that keep a branch at or
// below prefix.
func branchKeys(data map[string]string, prefix string) []string {
	var out []string
	for key := range data {
		if b, ok := workflows.BranchOfKey(key); ok && strings.HasPrefix(b, prefix) {
			out = append(out, key)
		}
	}
	return out
}

// cancelBranches ends the steps still running in the parallel step's
// open branches as skipped: an ask's or a poll's buttons close, an
// assistant's answer is canceled. What they did before stays.
func (s *Service) cancelBranches(ctx context.Context, a act) ([]workflows.StepRun, error) {
	inside := a.step.Path + "/branches/"
	steps, err := s.p.Store.RunSteps(ctx, a.r.ID)
	if err != nil {
		return nil, err
	}
	var out []workflows.StepRun
	for _, st := range steps {
		if st.State != workflows.StepRunning || !strings.HasPrefix(st.Path, inside) || !a.r.Reaches(st.Path) {
			continue
		}
		if err := s.closeForm(ctx, a.w, a.r.ID, st); err != nil {
			return nil, err
		}
		st.State, st.EndedAt = workflows.StepSkipped, a.now
		out = append(out, st)
	}
	return out, nil
}

// closeBranches closes the forms of the steps still open in other
// branches when a step ends the whole run, as a join would, and records
// them skipped; a run without open branches has none.
func (s *Service) closeBranches(ctx context.Context, j *job) error {
	if len(j.r.Positions()) < 2 {
		return nil
	}
	steps, err := s.p.Store.RunSteps(ctx, j.r.ID)
	if err != nil {
		return err
	}
	now := s.p.Now()
	for _, st := range steps {
		if st.State != workflows.StepRunning || !j.r.Reaches(st.Path) || recorded(j.records, st.Path) {
			continue
		}
		if err := s.closeForm(ctx, j.w, j.r.ID, st); err != nil {
			return err
		}
		st.State, st.EndedAt = workflows.StepSkipped, now
		j.records = append(j.records, st)
	}
	return nil
}

func recorded(records []workflows.StepRun, path string) bool {
	return slices.ContainsFunc(records, func(r workflows.StepRun) bool { return r.Path == path })
}

// rounds is how far a repeat step got, kept in the run's data under
// roundsKey: the rounds started, and when the first and the last did.
type rounds struct {
	n           int
	first, last time.Time
}

// roundsKey is the name under which a run keeps a repeat step's rounds.
func roundsKey(stepID string) string { return "run.rounds." + stepID }

func roundsOf(a act) rounds {
	parts := strings.Split(a.r.Data[roundsKey(a.step.ID)], " ")
	if len(parts) != 3 {
		return rounds{first: a.now}
	}
	n, _ := strconv.Atoi(parts[0])
	first, _ := time.Parse(time.RFC3339Nano, parts[1])
	last, _ := time.Parse(time.RFC3339Nano, parts[2])
	return rounds{n: n, first: first, last: last}
}

func (r rounds) String() string {
	return strconv.Itoa(r.n) + " " + r.first.UTC().Format(time.RFC3339Nano) + " " + r.last.UTC().Format(time.RFC3339Nano)
}

// repeat starts the step's next round once its time came, moving the run
// into its steps, whose last returns here (engine's Next), or ends the
// step: a button was pressed, an entry is done, its time or its rounds
// are over (docs/explanation/workflows.md, "Steps"). What ends it is asked
// before each round, so nobody is reminded of what is done. While it
// waits between rounds no job is held; a press wakes it at once.
func (s *Service) repeat(ctx context.Context, a act) (outcome, error) {
	at := roundsOf(a)
	every := time.Duration(definition.NumberOr(a.step.Fields, "everyMinutes", 1)) * time.Minute
	end := at.first.Add(workflows.RunTimeout)
	if minutes := definition.NumberOr(a.step.Fields, "forMinutes", 0); minutes > 0 {
		end = at.first.Add(time.Duration(minutes) * time.Minute)
	}
	next := at.last.Add(every)
	values := map[string]string{}
	key := "steps." + a.step.ID + "."
	by, err := s.pressedBy(ctx, a)
	if err != nil {
		return outcome{}, err
	}
	done, err := s.entryDone(a)
	if err != nil {
		return outcome{}, err
	}
	endedBy := ""
	switch {
	case by != (uuid.UUID{}):
		endedBy, values[key+"pressedBy"] = "pressed", by.String()
	case done:
		endedBy = "done"
	case at.n >= definition.NumberOr(a.step.Fields, "rounds", definition.MaxRounds):
		endedBy = "rounds"
	case at.n > 0 && !a.now.Before(end):
		endedBy = "time"
	}
	if endedBy != "" {
		values[key+"rounds"], values[key+"endedBy"] = strconv.Itoa(at.n), endedBy
		return outcome{values: values, dropped: []string{roundsKey(a.step.ID)}}, s.closeAwaited(ctx, a)
	}
	if at.n > 0 && a.now.Before(next) {
		if end.Before(next) {
			next = end
		}
		return outcome{waitUntil: next}, nil
	}
	if at.n > 0 {
		if err := s.closeRound(ctx, a); err != nil {
			return outcome{}, err
		}
	}
	at.n, at.last = at.n+1, a.now
	return outcome{
		into: a.prog.Into(a.step.Path, "do"), round: true, dropped: valuesOf(a.r.Data, a.prog.Within(a.step.Path)),
		values: map[string]string{roundsKey(a.step.ID): at.String()},
	}, nil
}

// closeAwaited closes the button the step waited for once it ended without
// a press: it would stand there and do nothing. Not while another repeat
// step may still wait for it: one that names it too, or a round to come of
// one around this one.
func (s *Service) closeAwaited(ctx context.Context, a act) error {
	message, err := targetOf(a, "untilPressed")
	if err != nil {
		return nil //nolint:nilerr // the step waits for no button, or its message was never posted
	}
	field, _ := a.step.Fields["untilPressed"].(string)
	awaited, _ := definition.WholeReference(field)
	waiting := a.prog.Count("untilPressed", func(text string) bool {
		ref, whole := definition.WholeReference(text)
		return whole && ref == awaited
	})
	if waiting > 1 || strings.Contains(a.step.Path, "/do/") {
		return nil
	}
	return s.closeMessages(ctx, a.w, message)
}

// closeRound closes the buttons the step's last round posted: the next
// round's take their place, and a press of theirs would find no step.
func (s *Service) closeRound(ctx context.Context, a act) error {
	steps, err := s.p.Store.RunSteps(ctx, a.r.ID)
	if err != nil {
		return err
	}
	inside := a.prog.Within(a.step.Path)
	var posted []uuid.UUID
	for _, st := range steps {
		if st.Kind != "post" || !slices.Contains(inside, st.StepID) || st.MessageID() == (uuid.UUID{}) {
			continue
		}
		if step, err := a.prog.Step(st.Path); err == nil && step.Fields["buttons"] != nil {
			posted = append(posted, st.MessageID())
		}
	}
	return s.closeMessages(ctx, a.w, posted...)
}

// valuesOf are the names of the run's data that hold what the steps of
// ids gave or keep: a round's steps start without the last one's.
func valuesOf(data map[string]string, ids []string) []string {
	var out []string
	for key := range data {
		for _, prefix := range []string{"steps.", "run.reminded.", "run.rounds.", "run.started."} {
			rest, ok := strings.CutPrefix(key, prefix)
			id, _, _ := strings.Cut(rest, ".")
			if ok && slices.Contains(ids, id) {
				out = append(out, key)
			}
		}
	}
	return out
}

// pressedBy is who pressed a button of the message the step waits for,
// zero while nobody did. A message deleted meanwhile is never pressed.
func (s *Service) pressedBy(ctx context.Context, a act) (uuid.UUID, error) {
	message, err := targetOf(a, "untilPressed")
	if err != nil {
		return uuid.UUID{}, nil //nolint:nilerr // the step waits for no button, or its message was never posted
	}
	// Read as who posted it, the account or a person's own.
	p, failed, err := s.principal(ctx, PosterID(a.w))
	if err != nil || failed != nil {
		return uuid.UUID{}, err
	}
	page, err := s.p.Chat.InteractionAnswers(identity.WithPrincipal(ctx, p), message, uuid.UUID{}, 1)
	if Refused(err) || err == nil && len(page.Items) == 0 {
		return uuid.UUID{}, nil
	}
	if err != nil {
		return uuid.UUID{}, err
	}
	return page.Items[0].UserID, nil
}

// entryDone reports whether the entry the step waits for is done. One
// that is gone, or that who acts for the run no longer reads, never will
// be: nothing is left to repeat for.
func (s *Service) entryDone(a act) (bool, error) {
	id, err := targetOf(a, "untilDone")
	if err != nil || s.p.Entries == nil {
		return false, nil //nolint:nilerr // the step waits for no entry, or the run has none
	}
	e, err := s.p.Entries.Entry(a.owner, id)
	if errors.Is(err, memory.ErrNotFound) || Refused(err) {
		return true, nil
	}
	return err == nil && e.Closed(), err
}

// Pressed wakes the repeat steps of the run that posted messageID, which
// may wait for its buttons (chat's interaction.answered).
func (s *Service) Pressed(ctx context.Context, messageID uuid.UUID) error {
	posted, err := s.p.Store.StepOf(ctx, messageID)
	if errors.Is(err, workflows.ErrNotFound) || err == nil && posted.Kind != "post" {
		return nil
	}
	if err != nil {
		return err
	}
	steps, err := s.p.Store.RunSteps(ctx, posted.RunID)
	if err != nil {
		return err
	}
	for _, st := range steps {
		if st.Kind == "repeat" && st.State == workflows.StepRunning {
			if _, err := s.p.Store.WakeStep(ctx, st.EffectID, s.p.Now()); err != nil {
				return err
			}
		}
	}
	return nil
}
