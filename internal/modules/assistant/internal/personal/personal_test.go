// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package personal_test

import (
	"bytes"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/personal"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/summaries"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles"
)

var now = time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)

func clock() time.Time { return now }

// The part keeps, when a deletion begins, the assistants the person owns;
// its erasure, after the core's (StageData), forgets runs, ratings, the
// evaluations of those assistants, keys, rules, skills, summaries and
// tasks, and runs again after a step failed.
func TestThePartErasesWhatTheAssistantsKeep(t *testing.T) {
	owned := uuid.NewV7()
	f := &fake{Owned: []uuid.UUID{owned}, Fail: map[string]error{"runs": errors.New("database down")}}
	part, person := f.part(clock), uuid.NewV7()
	if part.Stage != module.StageData {
		t.Error("the assistants record the person and act in nobody's name: they erase after the core")
	}
	kept, err := part.Prepare(t.Context(), person)
	if err != nil {
		t.Fatal(err)
	}
	if err := part.Erase(t.Context(), module.Erasure{Person: person, Kept: kept}); err == nil {
		t.Fatal("a failed step went unnoticed")
	}
	f.Fail, f.Calls, f.Owned = nil, nil, nil
	if err := part.Erase(t.Context(), module.Erasure{Person: person, Kept: kept}); err != nil {
		t.Fatal(err)
	}
	want := []string{"runs", "ratings", "assistants' evaluations", "ai keys", "ai rules", "skill proposals", "skills", "summaries", "tasks", "workspace files"}
	if !slices.Equal(f.Calls, want) {
		t.Errorf("calls %v, want %v", f.Calls, want)
	}
	if !slices.Equal(f.ErasedAssistants, []uuid.UUID{owned}) {
		t.Errorf("erased assistants %v, want those owned when the deletion began", f.ErasedAssistants)
	}
}

// The sweep hands the part the messages' expiries, and the runs, ratings
// and evaluations their own period.
func TestThePartAppliesRetention(t *testing.T) {
	f := &fake{ErasedRuns: 2}
	before := now.Add(-60 * 24 * time.Hour)
	removed, err := f.part(clock).Retain(t.Context(), module.Retention{Now: now, Expiries: []records.Expiry{{Before: before}}})
	if err != nil {
		t.Fatal(err)
	}
	if !f.ForgotErased || removed["runs"] != 2 {
		t.Errorf("the runs of erased accounts a released hold kept: %v, %v", f.ForgotErased, removed)
	}
	cut := now.Add(-3650 * 24 * time.Hour)
	if !f.ForgotBefore.Equal(cut) || !f.RatersForgotBefore.Equal(cut) || !f.EvaluationsExpiredBefore.Equal(cut) || !f.StartsExpiredAt.Equal(now) {
		t.Errorf("runs %v, raters %v, evaluations %v, starts %v", f.ForgotBefore, f.RatersForgotBefore, f.EvaluationsExpiredBefore, f.StartsExpiredAt)
	}
	if len(f.SummariesExpired) != 1 || !f.SummariesExpired[0].Before.Equal(before) {
		t.Errorf("summaries %+v", f.SummariesExpired)
	}
	if len(f.FilesExpired) != 1 || !f.FilesExpired[0].Before.Equal(before) {
		t.Errorf("workspace files %+v", f.FilesExpired)
	}
}

// A visitor's traces: its channels' rules and the summaries of every
// channel it touched.
func TestThePartRemovesAVisitorsTraces(t *testing.T) {
	f := &fake{}
	general, own := uuid.NewV7(), uuid.NewV7()
	trace := records.VisitorTrace{Touched: []uuid.UUID{own, general}, Created: []uuid.UUID{own}}
	if err := f.part(clock).Traces(t.Context(), module.Erasure{Person: uuid.NewV7(), Visitor: true, Trace: trace}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.Calls, []string{"visitor rules"}) || !slices.Equal(f.VisitorRuleChannels, []uuid.UUID{own}) {
		t.Errorf("calls %v, rules %v", f.Calls, f.VisitorRuleChannels)
	}
	if len(f.SummariesExpired) != 2 || f.SummariesExpired[0].Channel != own || f.SummariesExpired[1].Channel != general {
		t.Errorf("summaries expired %+v, want every channel it touched", f.SummariesExpired)
	}
}

// The export writes exactly the fields of the fragment's x-personal-data,
// in the contract's shape (moduletest.Export).
func TestThePartExportsInTheContractsShape(t *testing.T) {
	me := uuid.NewV7()
	f := &fake{}
	assistantsPart(f, me)
	got := moduletest.Export(t, "assistant", f.part(clock), me)
	if len(got.AiProviders) != 1 || got.AiProviders[0].Last4 != "1234" {
		t.Errorf("keys %+v", got.AiProviders)
	}
	if len(got.AiRules) != 1 || *got.AiRules[0].Pattern != `DE\d{20}` || got.AiRules[0].MaxChars != nil ||
		len(got.AiConfirmations) != 2 || got.AiConfirmations[0].Tool != "react" || got.AiConfirmations[0].Input == nil ||
		got.AiConfirmations[1].Answer == nil || *got.AiConfirmations[1].Answer != "PDF" {
		t.Errorf("assistant rules and confirmations: %+v %+v", got.AiRules, got.AiConfirmations)
	}
	if len(got.Skills) != 1 || got.Skills[0].Body != "Answer in French." || len(got.Skills[0].Files) != 1 {
		t.Errorf("skills %+v", got.Skills)
	}
	if p := got.SkillProposals; len(p) != 1 || p[0].Reason != "The steps missed the sign-off." || p[0].SkillId == nil || len(p[0].Files) != 1 {
		t.Errorf("skill proposals %+v", p)
	}
	summariesExported(t, got)
	assistantsExported(t, got)
	// A text file with its text, a binary one by name and size alone.
	files := got.AiWorkspaceFiles
	if len(files) != 2 || files[0].Text == nil || *files[0].Text != "# Plan\n" || files[1].Text != nil || files[1].ThreadRootId != nil {
		t.Errorf("workspace files %+v", files)
	}
}

// assistantsPart is what the assistants keep of the person.
func assistantsPart(modules *fake, me uuid.UUID) {
	modules.Keys = []personal.AIKey{{Provider: "openai", Last4: "1234"}}
	modules.Summaries = []summaries.Summary{{PersonID: me, Text: "The locker code is 4711.", Messages: []uuid.UUID{uuid.NewV7()}}}
	modules.Rules = []personal.AIRule{{Name: "iban", Action: "redact", Pattern: `DE\d{20}`, Mode: "active"}}
	modules.Asked = []runs.Confirmation{{
		ID: uuid.NewV7(), Call: runs.ToolCall{Name: "react"}, Target: "messages/x", State: runs.ConfirmationRefused,
		Job: chat.AnswerJob{ReplyID: uuid.NewV7(), RequestedBy: me},
	}, {
		ID: uuid.NewV7(), Call: runs.ToolCall{Name: runs.AskTool, Input: map[string]any{"question": "PDF or Word?"}}, Target: "messages/x",
		State: runs.ConfirmationConfirmed, Answer: "PDF", Job: chat.AnswerJob{ReplyID: uuid.NewV7(), RequestedBy: me},
	}}
	modules.Files = []workfiles.ExportedFile{
		{ChannelID: uuid.NewV7(), Path: "notes/plan.md", Size: 7, Text: "# Plan\n", UpdatedAt: now},
		{ChannelID: uuid.NewV7(), Path: "chart.png", Size: 120, UpdatedAt: now},
	}
	modules.Skills = []personal.Skill{{Name: "my-notes", Network: "offline", Body: "Answer in French.", Files: []personal.SkillFile{{Path: "SKILL.md", Size: 80}}}}
	modules.Proposals = []personal.SkillProposal{{
		SkillID: uuid.NewV7(), Scope: "person", Name: "my-notes", Reason: "The steps missed the sign-off.", Body: "Answer in French; sign off.",
		Files: []personal.SkillFile{{Path: "SKILL.md", Size: 90}},
	}}
	modules.Assistants = ownAssistants()
}

// ownAssistants is what the person's assistant keeps of their writing: a
// version, a set and an evaluation against a candidate.
func ownAssistants() personal.AssistantFeedback {
	helper, at := uuid.NewV7(), time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	return personal.AssistantFeedback{
		Versions: []personal.AssistantVersion{{
			AssistantID: helper, Version: 1, Provider: "anthropic", Model: "claude-sonnet-5-5", Instructions: "Be brief.", CreatedAt: at,
		}},
		Sets: []personal.EvaluationSet{{ID: uuid.NewV7(), AssistantID: helper, Name: "Support", Questions: []string{"Why?"}, CreatedAt: at, UpdatedAt: at}},
		Evaluations: []personal.Evaluation{{
			ID: uuid.NewV7(), AssistantID: helper, SetName: "Support", Questions: []string{"Why?"}, State: "done", CreatedAt: at,
			Sides: [2]personal.EvaluationSide{
				{Version: 1, Provider: "anthropic", Model: "claude-sonnet-5-5"}, {Provider: "anthropic", Model: "claude-haiku-5", Instructions: "Be kind."},
			},
			Answers: []personal.EvaluationAnswer{
				{Question: 0, Side: 0, Text: "Because.", State: "done", CostUSD: 0.25},
				{Question: 0, Side: 1, State: "failed", Problem: "rateLimited"},
			},
		}},
	}
}

func assistantsExported(t *testing.T, got api.PersonalDataExport) {
	t.Helper()
	if len(got.AssistantVersions) != 1 || got.AssistantVersions[0].Instructions != "Be brief." ||
		len(got.EvaluationSets) != 1 || got.EvaluationSets[0].Questions[0] != "Why?" {
		t.Errorf("versions and sets %+v %+v", got.AssistantVersions, got.EvaluationSets)
	}
	if len(got.Evaluations) != 1 {
		t.Fatalf("evaluations %+v", got.Evaluations)
	}
	e := got.Evaluations[0]
	if e.SetId != nil || e.Sides[1].Version != nil || e.Sides[1].Instructions != "Be kind." || e.Sides[0].CostUsd != 0.25 ||
		len(e.Answers) != 2 || e.Answers[0].Markdown != "Because." || *e.Answers[1].Problem != "rateLimited" {
		t.Errorf("evaluation %+v", e)
	}
}

func summariesExported(t *testing.T, got api.PersonalDataExport) {
	t.Helper()
	if len(got.AiSummaries) != 1 || got.AiSummaries[0].Text != "The locker code is 4711." || got.AiSummaries[0].Messages != 1 {
		t.Errorf("summaries %+v", got.AiSummaries)
	}
}

// An erasure names the runs a legal hold keeps naming the person, as
// chat's does its messages (GDPR Art. 17(3)(e)).
func TestTheErasureNamesTheRunsAHoldKeeps(t *testing.T) {
	var logged bytes.Buffer
	f := &fake{HeldRuns: 2, Log: slog.New(slog.NewTextHandler(&logged, nil))}
	person := uuid.NewV7()
	err := f.part(clock).Erase(t.Context(), module.Erasure{Person: person})
	if err != nil || !strings.Contains(logged.String(), "legal hold") || !strings.Contains(logged.String(), "runs=2") {
		t.Errorf("erase: %v, logged %q", err, logged.String())
	}
}
