// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package personal

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/summaries"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles"
)

// Ports are what the assistants keep of a person: runs, ratings
// and their own assistants' evaluations, AI keys, rules and confirmations,
// skills, the summaries of conversations, the files of workspaces and what assistants do later for
// them. Their connectors are the connectors module's.
type Ports struct {
	Runs       Runs
	Feedback   Feedback
	AIKeys     AIKeys
	AIRules    AIRules
	Skills     Skills
	Summaries  Summaries
	Tasks      Tasks
	Workspaces Workspaces
	// Log records what an erasure keeps for a legal hold; nil logs to
	// slog.Default.
	Log *slog.Logger
	// RunRetention is how long a run and a rating name who asked or rated,
	// and a finished evaluation is kept (ASSISTANT_RUN_RETENTION).
	RunRetention time.Duration
	// Now is the clock; nil reads time.Now.
	Now func() time.Time
}

// Part is the assistants' part of a person's data. It keeps, when a deletion begins,
// the assistants the person owns, as identity hands them to the
// organization; their evaluations and older versions go by those ids.
func Part(p Ports) module.Personal {
	if p.Now == nil {
		p.Now = time.Now
	}
	if p.Log == nil {
		p.Log = slog.Default()
	}
	return module.Personal{
		Prepare: func(ctx context.Context, person uuid.UUID) ([]byte, error) {
			owned, err := p.Feedback.OwnedAssistants(ctx, person)
			if err != nil {
				return nil, err
			}
			return json.Marshal(owned)
		},
		Traces: p.traces, Erase: p.erase, Export: p.export, Retain: p.retain,
	}
}

// traces removes, for a demo visitor, the event rules it created and every
// rule of the channels it created, and the summaries of every channel it
// touched, before its deletion clears its name.
func (p Ports) traces(ctx context.Context, e module.Erasure) error {
	if err := p.AIRules.EraseVisitorRules(ctx, e.Person, e.Trace.Created); err != nil {
		return err
	}
	for _, channelID := range e.Trace.Touched {
		if _, err := p.Summaries.ExpireSummaries(ctx, records.Expiry{Before: p.Now().Add(time.Minute), Channel: channelID}); err != nil {
			return err
		}
	}
	return nil
}

func (p Ports) erase(ctx context.Context, e module.Erasure) error {
	var owned []uuid.UUID
	if len(e.Kept) > 0 {
		if err := json.Unmarshal(e.Kept, &owned); err != nil {
			return fmt.Errorf("the assistants kept: %w", err)
		}
	}
	person := e.Person
	steps := []struct {
		what string
		run  func() error
	}{
		{"runs", func() error { return p.forgetRuns(ctx, person) }},
		{"ratings of answers", func() error { return p.Feedback.EraseRatings(ctx, person) }},
		{"assistants' evaluations and older versions", func() error { return p.Feedback.EraseAssistantFeedback(ctx, owned) }},
		{"AI keys and limit", func() error { return p.AIKeys.ErasePerson(ctx, person) }},
		{"rules and confirmations", func() error { return p.AIRules.EraseRules(ctx, person) }},
		{"skill proposals", func() error { return p.Skills.EraseProposalsOf(ctx, person) }},
		{"skills", func() error { return p.Skills.EraseSkillsOf(ctx, person) }},
		{"summaries of direct conversations", func() error {
			_, err := p.Summaries.DeletePersonSummaries(ctx, person, uuid.UUID{})
			return err
		}},
		{"follow-ups, tasks and long jobs", func() error { return p.Tasks.EraseOf(ctx, person) }},
		{"workspace files", func() error { return p.Workspaces.EraseFilesOf(ctx, person) }},
	}
	for _, step := range steps {
		if err := step.run(); err != nil {
			return fmt.Errorf("%s: %w", step.what, err)
		}
	}
	return nil
}

// forgetRuns makes the person's runs name nobody and logs how many a
// legal hold keeps naming them (docs/explanation/legal-holds.md); the retention sweep makes
// those name nobody once no hold keeps them (retain, ForgetErased).
func (p Ports) forgetRuns(ctx context.Context, person uuid.UUID) error {
	kept, err := p.Runs.Forget(ctx, person)
	if err == nil && kept > 0 {
		p.Log.InfoContext(ctx, "erasure keeps the runs a legal hold covers naming who asked", slog.String("user", person.String()), slog.Int("runs", kept))
	}
	return err
}

// retain makes runs and ratings past the run retention name nobody, and
// the runs of erased accounts once no legal hold keeps them (docs/explanation/legal-holds.md);
// it deletes the evaluations finished before it and the starts that count
// for no limit any more, and the summaries whose oldest message went.
func (p Ports) retain(ctx context.Context, r module.Retention) (module.Removed, error) {
	out := module.Removed{}
	cut := r.Now.Add(-p.RunRetention)
	var errs []error
	count := func(what string, n int, err error) {
		out[what] += n
		errs = append(errs, err)
	}
	n, err := p.Runs.ForgetBefore(ctx, cut)
	count("runs", n, err)
	n, err = p.Runs.ForgetErased(ctx)
	count("runs", n, err)
	n, err = p.Feedback.ForgetRatersBefore(ctx, cut)
	count("ratings", n, err)
	n, err = p.Feedback.ExpireEvaluationsBefore(ctx, cut)
	count("evaluations", n, err)
	n, err = p.Feedback.ExpireEvaluationStarts(ctx, r.Now)
	count("evaluationStarts", n, err)
	for _, e := range r.Expiries {
		n, err = p.Summaries.ExpireSummaries(ctx, e)
		count("summaries", n, err)
		n, err = p.Workspaces.ExpireFiles(ctx, e)
		count("workspaceFiles", n, err)
	}
	return out, errors.Join(errs...)
}

// mine is what the assistants keep of the person, read before the export
// is written.
type mine struct {
	ratings    []AnswerRating
	assistants AssistantFeedback
	keys       []AIKey
	skills     []Skill
	proposals  []SkillProposal
	rules      []AIRule
	eventRules []AIEventRule
	asked      []runs.Confirmation
	summaries  []summaries.Summary
	files      []workfiles.ExportedFile
}

func (p Ports) export(ctx context.Context, me uuid.UUID) (func(module.ExportWriter), error) {
	var m mine
	var err error
	if m.keys, err = p.AIKeys.PersonalKeys(ctx, me); err != nil {
		return nil, err
	}
	if m.skills, err = p.Skills.PersonalSkills(ctx, me); err != nil {
		return nil, err
	}
	if m.proposals, err = p.Skills.PersonalProposals(ctx, me); err != nil {
		return nil, err
	}
	if m.rules, m.asked, err = p.AIRules.RulesOf(ctx, me); err != nil {
		return nil, err
	}
	if m.eventRules, err = p.AIRules.EventRulesOf(ctx, me); err != nil {
		return nil, err
	}
	if m.ratings, err = p.Feedback.RatingsOf(ctx, me); err != nil {
		return nil, err
	}
	if m.assistants, err = p.Feedback.AssistantFeedbackOf(ctx, me); err != nil {
		return nil, err
	}
	if m.summaries, err = p.Summaries.PersonSummaries(ctx, me, uuid.UUID{}); err != nil {
		return nil, err
	}
	if m.files, err = p.Workspaces.FilesOf(ctx, me); err != nil {
		return nil, err
	}
	runs := p.Runs.RunsBy(ctx, me)
	return func(w module.ExportWriter) {
		w.Items("assistantRuns", module.Each(runs, run))
		m.write(w)
	}, nil
}

func (m mine) write(w module.ExportWriter) {
	w.Items("answerRatings", module.All(m.ratings, answerRating))
	w.Items("assistantVersions", module.All(m.assistants.Versions, assistantVersion))
	w.Items("evaluationSets", module.All(m.assistants.Sets, evaluationSet))
	w.Items("evaluations", module.All(m.assistants.Evaluations, evaluation))
	w.Items("evaluationStarts", module.All(m.assistants.EvaluationStarts, evaluationStart))
	w.Items("aiKeys", module.All(m.keys, aiKey))
	w.Items("aiRules", module.All(m.rules, aiRule))
	w.Items("aiEventRules", module.All(m.eventRules, aiEventRule))
	w.Items("aiConfirmations", module.All(m.asked, aiConfirmation))
	w.Items("aiSummaries", module.All(m.summaries, aiSummary))
	w.Items("skills", module.All(m.skills, skill))
	w.Items("skillProposals", module.All(m.proposals, skillProposal))
	w.Items("aiWorkspaceFiles", module.All(m.files, workspaceFile))
}
