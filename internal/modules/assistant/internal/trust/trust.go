// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package trust holds the countermeasures of a tool call a trust rule
// lifts (docs/explanation/trust-rules.md). The rules decide that a call may run without asking
// (hooks/trust.go); before it runs, the answer loop checks it here: a
// call after a tool result is tainted (Taint), as is one beyond the
// person's own words (Named) in a run that read what others wrote; its
// destinations are known when the person's own words name them (Known),
// under a broad rule a tainted call to a new destination needs the
// judge's yes (Judge), three denials in a row make the answer ask for
// every call, and the rule's rate caps hold (Guard). Each failure asks the
// person, never refuses. A call a rule let run shows a receipt on the
// answer (Receipt).
package trust

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// MaxJudgeStreak is how many denials of the judge in a row make an
// answer ask for every call a rule would lift.
const MaxJudgeStreak = 3

// Trace is how a call was decided, for its audit: the tools whose
// results tainted it, who decided (a rule with its level, or the
// person), the judge's verdict (its reason goes to the person's card,
// never the audit) and the rule's count in the last hour.
type Trace struct {
	TaintedBy []string
	DecidedBy string
	Judge     string
	Rate      string
}

// Guard checks the calls trust rules lift in one run: the judge calls
// Writer, and Uses counts each rule's calls for its rate caps (nil counts
// none).
type Guard struct {
	Writer runs.Writer
	Uses   runs.TrustUses
	Now    func() time.Time
}

// Lifted is a call a trust rule lifts, as the countermeasures read it:
// the call, the rule, the person's own words in this answer (Words) and
// the run's call, whose provider, model and key the judge uses.
type Lifted struct {
	Call  runs.ToolCall
	Rule  *runs.Trusted
	Words []string
	Run   runs.Call
	// Counted says the api counts the call as it runs it: the caps are
	// only read here (runs.TrustUses.Within).
	Counted bool
}

// Check applies the rule's countermeasures to l, in order: after
// MaxJudgeStreak denials of the judge in a row (streak, which it counts)
// every rule stops for the rest of the answer; a tainted call to a new
// destination under a broad rule needs the judge's yes; the rule's rate
// caps hold. asks says the person is asked, and why; judged is what the
// judge's call used, nil when it did not run.
func (g Guard) Check(ctx context.Context, l Lifted, streak *int, tr *Trace) (why runs.Ask, asks bool, judged *runs.Usage) {
	t := l.Rule
	tr.DecidedBy = "rule:" + t.Hook.String() + ":" + string(t.Level)
	if *streak >= MaxJudgeStreak {
		return runs.Ask{Reason: runs.AskJudgeStreak}, true, nil
	}
	if t.Judge {
		ok, reason, used := Judge(ctx, g.Writer, l.Run, l.Words, l.Call)
		judged = &used
		tr.Judge = "allowed"
		if !ok {
			*streak++
			tr.Judge = "denied"
			return runs.Ask{Reason: runs.AskJudge, JudgeReason: reason}, true, judged
		}
		*streak = 0
	}
	if g.Uses == nil {
		return runs.Ask{}, false, judged
	}
	// The call is counted as it is let through, in one step with the
	// check (runs.TrustUses.UseWithin): a call that then fails still counts,
	// which makes the next one ask sooner at worst. One the api counts as
	// it runs it is only checked here, so the person is asked before the
	// api would refuse it.
	use := g.Uses.UseWithin
	if l.Counted {
		use = g.Uses.Within
	}
	ok, used, err := use(ctx, t.Hook, g.Now(), t.External, runs.Caps{Calls: t.CallsPerHour, External: t.ExternalPerHour})
	tr.Rate = strconv.Itoa(used.Calls) + "/" + strconv.Itoa(t.CallsPerHour) + "," + strconv.Itoa(used.External) + "/" + strconv.Itoa(t.ExternalPerHour)
	if err != nil || !ok {
		return runs.Ask{Reason: runs.AskRate}, true, judged
	}
	return runs.Ask{}, false, judged
}

// Receipt is the step a call a rule lets run shows on the answer: the
// tool, where it sends and the rule, which the person can revoke there.
func Receipt(tool string, t *runs.Trusted, hc runs.HookCall) chat.AnswerStep {
	s := chat.AnswerStep{Tool: tool}
	if t == nil {
		return s
	}
	var to []string
	for _, d := range hc.Destinations {
		if d.Matchable() {
			to = append(to, d.Value)
		}
	}
	s.Rule, s.To = t.Hook, strings.Join(to, ", ")
	return s
}
