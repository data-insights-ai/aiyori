// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package moduletools

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
)

// Rules are the rule chain a run passes and the people's yes to its
// calls, as the api reads them from its database (hooks.Service): the
// api decides a write that needs a yes itself, with the work role's own
// evaluator (hooks.Chain), on nothing the work role says.
type Rules interface {
	Chain(ctx context.Context, rs runs.RunScope) (runs.Chain, error)
	Spend(ctx context.Context, id, runID, personID uuid.UUID, call runs.ToolCall) error
	// Use counts a call a trust rule lets run against its hourly caps, the
	// api alone writing the count; UseRule counts one of the work role's
	// own tools by the rule's id, a rule of the run's chain (trustUses).
	Use(ctx context.Context, t *runs.Trusted) (bool, error)
	UseRule(ctx context.Context, rs runs.RunScope, id uuid.UUID, external int) (bool, runs.Caps, error)
}

// scopeOf is whose rules a run of g passes, bound as the work role binds
// them (runs.HookScopeOf): a private answer's as a direct conversation's,
// any other as a mention's. A slash command runs in the work role
// (commands.CommandWorker) and reaches cleared with place command; it
// binds its caller's own rules (PersonID), which a direct conversation's
// binding gives too: its AskerID is the same person and adds only their
// trust rules, which PersonID already binds.
func scopeOf(g runs.ToolGrant) runs.RunScope {
	asked := chat.AskedByMention
	if g.Place == runs.PlaceAnswers || g.Place == runs.PlaceCommand {
		asked = chat.AskedByDirect
	}
	return runs.HookScopeOf(chat.AnswerJob{AssistantID: g.AssistantID, ChannelID: g.ChannelID, RequestedBy: g.RequestedBy, Asked: asked})
}

// What the model reads of a write the api does not run.
const (
	writeDenied      = "a rule of this workspace does not allow this call; it did not run"
	writeUnconfirmed = "this call needs the person's confirmation, and it has none; it did not run"
	writeCapped      = "the rule that lets this call run has reached its calls for this hour; ask the person, or try again later"
)

// cleared is the input a write runs with when the rules let it run, as
// the api decides them on its own database (Rules), or what the model
// reads instead. The call is prepared and judged as the work role does
// (tools.ModuleCall, runs.Chain.Request): a denial refuses it; one that
// asks runs only on a yes the api's decision wrote for this run and this
// tool and input, spent with it (Rules.Spend); a trust rule lets it run
// when the api finds it holds and counts it within the rule's hourly caps
// (Rules.Use). Only the judge stays the work role's: it alone knows what
// the run read before (taint), which decides whether a call goes to it.
func (p Ports) cleared(ctx context.Context, run grantedRun, t module.AssistantTool, c callRequest) (jsontext.Value, string) {
	var input map[string]any
	if err := json.Unmarshal(c.Input, &input); err != nil || input == nil {
		return nil, tools.ToolError(tools.ErrToolInput)
	}
	args, err := tools.ModuleCall(ctx, Local(p.Sources), run.at, t, input)
	if err != nil {
		return nil, tools.ToolError(err)
	}
	chain, err := p.Rules.Chain(ctx, run.scope)
	if err != nil {
		p.Log.LogAttrs(ctx, slog.LevelError, "a run's rules", slog.String("run", run.at.RunID.String()), slog.Any("error", err))
		return nil, toolFailed
	}
	hc := tools.ModuleHookCall(t, args, run.at.ChannelID, run.unattended)
	v := chain.Request(hc)
	if v.Outcome == runs.OutcomeConfirm && c.Confirmation != (uuid.UUID{}) {
		hc.Confirmed = true
		if v = chain.Request(hc); v.Outcome == runs.OutcomePass {
			if refused := p.spent(ctx, run, c.Confirmation, runs.ToolCall{Name: t.Name, Input: input}); refused != "" {
				return nil, refused
			}
		}
	}
	switch v.Outcome {
	case runs.OutcomeDeny:
		return nil, writeDenied
	case runs.OutcomeConfirm:
		return nil, writeUnconfirmed
	case runs.OutcomePass:
	}
	if v.Trust != nil && !p.used(ctx, run, v.Trust) {
		return nil, writeCapped
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, toolFailed
	}
	return raw, ""
}

// spent uses the person's yes for call, once, or says what the model
// reads instead.
func (p Ports) spent(ctx context.Context, run grantedRun, yes uuid.UUID, call runs.ToolCall) string {
	err := p.Rules.Spend(ctx, yes, run.at.RunID, run.at.PersonID, call)
	switch {
	case errors.Is(err, hooks.ErrNotConfirmed):
		return writeUnconfirmed
	case err != nil:
		p.Log.LogAttrs(ctx, slog.LevelError, "spend a confirmation", slog.String("run", run.at.RunID.String()), slog.Any("error", err))
		return toolFailed
	}
	return ""
}

// used counts a call trust lets run within its hourly caps; false when
// they are reached, or the count failed.
func (p Ports) used(ctx context.Context, run grantedRun, trust *runs.Trusted) bool {
	ok, err := p.Rules.Use(ctx, trust)
	if err != nil {
		p.Log.LogAttrs(ctx, slog.LevelError, "count a trust rule's use", slog.String("run", run.at.RunID.String()), slog.Any("error", err))
	}
	return ok
}

// useRequest counts a call of the work role's own tools in a run under
// a trust rule, with its outside recipients.
type useRequest struct {
	Run      uuid.UUID `json:"run"`
	Rule     uuid.UUID `json:"rule"`
	External int       `json:"external"`
}

// useAnswer is whether the call stays within the rule's caps, and what
// the hour had used before it.
type useAnswer struct {
	OK       bool `json:"ok"`
	Calls    int  `json:"calls"`
	External int  `json:"external"`
}

// trustUses counts a call the work role runs itself (web, browser,
// sandbox, connectors) under a trust rule, against the caps the api reads
// for the rule: the work role writes no count, so it cannot wipe one.
// 404 for a run the api granted nothing (any more) and for a rule that is
// no active trust rule of the run's chain, so a run spends no other
// rule's budget.
func (p Ports) trustUses(w http.ResponseWriter, r *http.Request) {
	var u useRequest
	if err := json.UnmarshalRead(io.LimitReader(r.Body, 1<<12), &u); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	run, granted := p.granted(r.Context(), module.AssistantToolContext{RunID: u.Run})
	if !granted {
		http.NotFound(w, r)
		return
	}
	ok, used, err := p.Rules.UseRule(r.Context(), run.scope, u.Rule, u.External)
	switch {
	case errors.Is(err, assistant.ErrNotFound):
		http.NotFound(w, r)
	case err != nil:
		p.Log.LogAttrs(r.Context(), slog.LevelError, "count a trust rule's use", slog.String("rule", u.Rule.String()), slog.Any("error", err))
		http.Error(w, "failed", http.StatusInternalServerError)
	default:
		write(w, useAnswer{OK: ok, Calls: used.Calls, External: used.External})
	}
}
