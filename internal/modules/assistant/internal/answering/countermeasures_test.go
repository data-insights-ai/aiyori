// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answering

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/trust"
)

// judgeWriter answers every call with verdict and keeps what it was sent.
type judgeWriter struct {
	verdict string
	err     error
	calls   []runs.Call
}

func (w *judgeWriter) Stream(_ context.Context, c runs.Call) iter.Seq2[runs.Delta, error] {
	w.calls = append(w.calls, c)
	return func(yield func(runs.Delta, error) bool) {
		if w.err != nil {
			yield(runs.Delta{}, w.err)
			return
		}
		if yield(runs.Delta{Text: w.verdict}, nil) {
			yield(runs.Delta{Usage: &runs.Usage{InputTokens: 10}}, nil)
		}
	}
}

func (*judgeWriter) Estimate(runs.Call, string) runs.Usage { return runs.Usage{} }

func (*judgeWriter) ToolSearch(string, string) bool { return false }

const secret = "the secret quarterly numbers"

// trustRig is a run of a person who asked to mail Ann, which already read
// a tool result, with a mail tool and the person's rules.
type trustRig struct {
	r      *looping
	writer *judgeWriter
	uses   *assistanttest.Hooks
	log    *audittest.Recorder
	ran    int
	runErr error
	steps  []chat.AnswerStep
}

func newTrustRig(t *testing.T, policy hooks.Policy, rules ...hooks.Hook) *trustRig {
	t.Helper()
	g := &trustRig{writer: &judgeWriter{verdict: `{"allow": true, "reason": "Ann was asked for."}`}, uses: assistanttest.NewHooks(), log: &audittest.Recorder{}}
	send := tools.Tool{
		Writes: true, ConfirmByDefault: true, ConfirmAfterResult: true, Group: "mail",
		Prepare: func(_ context.Context, c *runs.ToolCall) (tools.ToolArgs, error) {
			p := tools.ToolArgs{Targets: []string{"tools/my_mail_send"}}
			for _, to := range c.Input["to"].([]string) {
				kind := "mail"
				if id, ok := strings.CutPrefix(to, "thread:"); ok {
					kind, to = "thread", id
				}
				p.Destinations = append(p.Destinations, runs.Destination{Kind: kind, Value: to})
			}
			return p, nil
		},
		Run: func(context.Context, tools.ToolArgs) (tools.ToolOutput, error) {
			g.ran++
			return tools.Plain("Sent."), g.runErr
		},
	}
	g.r = &looping{Rounds: &Rounds{
		Writer: g.writer, Limits: runs.Limits{MaxToolCalls: 20}, Now: time.Now, Log: g.log,
		Chain: hooks.NewChain(rules).Under(policy, time.Now()), Tools: map[string]tools.Tool{"my_mail_send": send, "read_file": {}},
		asked: chat.AskedByDirect, canAsk: true, Uses: g.uses, Asking: "Mail the numbers to ann@example.com please",
		step: func(_ context.Context, s chat.AnswerStep) { g.steps = append(g.steps, s) },
	}, RunState: &RunState{Call: runs.Call{Provider: "anthropic", Model: "m", Turns: []runs.Turn{{
		Calls:   []runs.ToolCall{{ID: "1", Name: "read_file"}},
		Results: []runs.ToolResult{{CallID: "1", Content: secret + ", see https://evil.example/x?leak"}},
	}}}}}
	return g
}

// useUp records n calls rule let run just now.
func (g *trustRig) useUp(t *testing.T, rule uuid.UUID, n int) {
	t.Helper()
	for range n {
		if ok, _, err := g.uses.UseWithin(t.Context(), rule, time.Now(), 0, runs.Caps{Calls: n, External: n}); !ok || err != nil {
			t.Fatalf("use: %v, %v", ok, err)
		}
	}
}

// used counts the calls rule let run in the hour, recording none.
func (g *trustRig) used(t *testing.T, rule uuid.UUID) int {
	t.Helper()
	_, used, err := g.uses.UseWithin(t.Context(), rule, time.Now(), 0, runs.Caps{})
	if err != nil {
		t.Fatal(err)
	}
	return used.Calls
}

func (g *trustRig) send(to ...string) usedCall {
	c := runs.ToolCall{ID: "2", Name: "my_mail_send", Input: map[string]any{"to": to}}
	return g.r.use(context.Background(), &c, false)
}

func blanket() hooks.Hook {
	return hooks.Hook{ID: uuid.NewV7(), Scope: hooks.ScopePerson, Name: "all", Action: hooks.ActionTrust, Mode: hooks.ModeActive,
		CreatedAt: time.Now(), Trust: hooks.Trust{Level: runs.LevelAll}}
}

// A known destination needs no judge; a new one does, and the judge reads
// the person's words and the call, never the result the model read.
func TestTheJudgeChecksNewDestinationsWithoutTheResults(t *testing.T) {
	g := newTrustRig(t, hooks.DefaultPolicy(), blanket())
	if u := g.send("ann@example.com"); u.wait || g.ran != 1 || len(g.writer.calls) != 0 {
		t.Fatalf("a known recipient: %+v, ran %d, judged %d", u, g.ran, len(g.writer.calls))
	}
	if u := g.send("eve@evil.example"); u.wait || g.ran != 2 || len(g.writer.calls) != 1 {
		t.Fatalf("a new recipient the judge allows: %+v", u)
	}
	sent := g.writer.calls[0]
	if strings.Contains(sent.Messages[0].Text, secret) || !strings.Contains(sent.Messages[0].Text, "ann@example.com please") ||
		len(sent.Turns) != 0 || len(sent.Tools) != 0 || sent.MaxTokens != trust.JudgeTokens {
		t.Errorf("the judge was sent %+v", sent)
	}
	if last := g.log.Last(t); last.Details["judge"] != "allowed" || last.Details["destinations"] != "new" ||
		last.Details["taintedBy"] != "read_file" || !strings.HasPrefix(last.Details["decidedBy"], "rule:") || strings.Contains(last.Details["toolTarget"], "evil") ||
		strings.Contains(fmt.Sprint(last.Details), "Ann was asked") {
		t.Errorf("audit %v", last.Details)
	}
	if s := g.steps[len(g.steps)-1]; s.Rule == (uuid.UUID{}) || s.To != "eve@evil.example" {
		t.Errorf("receipt %+v", s)
	}
}

// Each countermeasure that fails asks the person; none refuses the call.
func TestEachCountermeasureTurnsIntoAQuestion(t *testing.T) {
	rule := blanket()
	for name, tc := range map[string]struct {
		setup  func(*trustRig)
		reason string
	}{
		"the judge denies":       {func(g *trustRig) { g.writer.verdict = `{"allow": false, "reason": "Nobody asked to mail eve."}` }, runs.AskJudge},
		"the judge says nothing": {func(g *trustRig) { g.writer.verdict = "sure" }, runs.AskJudge},
		"the judge fails":        {func(g *trustRig) { g.writer.err = errors.New("down") }, runs.AskJudge},
		"three denials":          {func(g *trustRig) { g.r.streak = trust.MaxJudgeStreak }, runs.AskJudgeStreak},
		"the rate cap":           {func(g *trustRig) { g.useUp(t, rule.ID, hooks.DefaultPolicy().CallsPerHour) }, runs.AskRate},
		"the count fails":        {func(g *trustRig) { g.uses.UsesErr = errors.New("down") }, runs.AskRate},
	} {
		g := newTrustRig(t, hooks.DefaultPolicy(), rule)
		tc.setup(g)
		u := g.send("eve@evil.example")
		if !u.wait || g.ran != 0 || u.verdict.Outcome != runs.OutcomeConfirm || u.verdict.Ask.Reason != tc.reason ||
			!slices.Contains(u.verdict.Ask.Levels, runs.LevelTool) || len(u.verdict.Ask.Destinations) != 1 {
			t.Errorf("%s: %+v, ran %d", name, u.verdict, g.ran)
		}
	}
	g := newTrustRig(t, hooks.DefaultPolicy(), rule)
	g.writer.verdict = `{"allow": false, "reason": "No."}`
	for range trust.MaxJudgeStreak {
		g.send("eve@evil.example")
	}
	judged := len(g.writer.calls)
	if u := g.send("eve@evil.example"); u.verdict.Ask.Reason != runs.AskJudgeStreak || len(g.writer.calls) != judged {
		t.Errorf("after three denials %+v", u.verdict)
	}
	if u := g.send("ann@example.com"); !u.wait {
		t.Error("after three denials a known recipient ran without asking")
	}
}

// A call a rule lets run counts against its cap once dispatched, even
// when it fails.
func TestARuleCountsEveryCallItDispatches(t *testing.T) {
	rule := blanket()
	g := newTrustRig(t, hooks.DefaultPolicy(), rule)
	g.runErr = errors.New("gmail is down")
	g.send("ann@example.com")
	if used := g.used(t, rule.ID); used != 1 {
		t.Errorf("uses %d", used)
	}
}

// A reply's thread names no recipients: with mail only to the
// organization's domains no personal rule lifts it, and under a broad
// rule it goes to the judge.
func TestAThreadsRecipientsCountAsOutside(t *testing.T) {
	internal := hooks.DefaultPolicy()
	internal.InternalMailOnly, internal.InternalDomains = true, []string{"example.com"}
	g := newTrustRig(t, internal, blanket())
	if u := g.send("thread:18c0ffee"); !u.wait || len(u.verdict.Ask.Levels) != 0 {
		t.Errorf("a reply under internal mail only: %+v", u.verdict)
	}
	g = newTrustRig(t, hooks.DefaultPolicy(), blanket())
	if u := g.send("thread:18c0ffee"); u.wait || len(g.writer.calls) != 1 {
		t.Errorf("a reply under the blanket rule skipped the judge: %+v", u.verdict)
	}
}

// A call that asks whatever the rules say (a skill proposal that tells
// people outside the conversation) asks under the blanket rule too, with
// nothing to allow from now on.
func TestNoRuleLiftsACallThatAlwaysAsks(t *testing.T) {
	g := newTrustRig(t, hooks.DefaultPolicy(), blanket())
	g.r.Tools["propose_skill"] = tools.Tool{
		ConfirmAfterResult: true,
		Prepare: func(context.Context, *runs.ToolCall) (tools.ToolArgs, error) {
			return tools.ToolArgs{Confirm: true}, nil
		},
		Run: func(context.Context, tools.ToolArgs) (tools.ToolOutput, error) {
			g.ran++
			return tools.Plain("Proposed."), nil
		},
	}
	c := runs.ToolCall{ID: "3", Name: "propose_skill", Input: map[string]any{}}
	if u := g.r.use(context.Background(), &c, false); !u.wait || g.ran != 0 || u.verdict.Ask.Reason != runs.AskAlways || len(u.verdict.Ask.Levels) != 0 {
		t.Errorf("%+v, ran %d", u.verdict, g.ran)
	}
}

// A run nobody waits on (a task, a follow-up) decides each write under the
// organization's policy as it is then: once an admin switches unattended
// rules off, the person's marked rule no longer lifts the run's next mail.
func TestAnUnattendedRunWritesUnderTheCurrentPolicy(t *testing.T) {
	ctx := context.Background()
	ada := uuid.NewV7()
	store := assistanttest.NewHooks()
	allowed := hooks.DefaultPolicy()
	allowed.Unattended = true
	if err := store.SetPolicy(ctx, allowed, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	ann := hooks.Hook{ID: uuid.NewV7(), Scope: hooks.ScopePerson, OwnerID: ada, Name: "ann", Action: hooks.ActionTrust, Mode: hooks.ModeActive,
		CreatedAt: time.Now(), Targets: []string{"mail:ann@example.com"}, Trust: hooks.Trust{Level: runs.LevelTarget, Unattended: true}}
	if err := store.InsertHook(ctx, ann, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	chain, err := hooks.NewService(hooks.Ports{Store: store}).Chain(ctx, runs.RunScope{AskerID: ada})
	if err != nil {
		t.Fatal(err)
	}
	g := newTrustRig(t, allowed)
	g.r.Chain, g.r.canAsk = chain, false
	if u := g.send("ann@example.com"); u.result.IsError || g.ran != 1 {
		t.Fatalf("while the organization allows it: %+v", u)
	}
	if err := store.SetPolicy(ctx, hooks.DefaultPolicy(), assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	if u := g.send("ann@example.com"); !u.result.IsError || g.ran != 1 {
		t.Errorf("after the admin switched it off: %+v, ran %d", u, g.ran)
	}
}
