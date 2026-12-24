// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// The analysis below loads, builds and walks the whole program. The race
// detector checks none of it and makes it five times slower and three
// times larger (11 GB), past a CI runner's memory; make test runs this
// package once more without -race (GO_NORACE in the Makefile).

//go:build !race

package auditing

import (
	"go/constant"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/callgraph"
	"golang.org/x/tools/go/callgraph/rta"
	"golang.org/x/tools/go/callgraph/vta"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"

	"github.com/data-insights-ai/aiyori/internal/audit"
)

// builtinCall is the api's path to a built-in connector's tools: the work
// role holds connectors.Runtime, which calls remote servers alone.
const builtinCall = "workflows advance queue (api): a connector step calls a built-in connector (connectors.Service.StartCall)"

// documentTool is the api's path to an edit of automation: the work role
// asks the api for a module's tools (moduletools.NewClient), which run
// there (moduletools.Local).
const documentTool = "edit_document (api: the assistant's internal module tools), a workflow's document step (api, advance queue)"

// apiRecords are actions the call graph below reaches from the work role
// that only the api records. The analysis cannot tell the roles' River
// queues apart, nor the closures both roles hand to module.Every,
// module.Round and a store's InTx, so it reaches some of the api's code;
// each line names the api's path. A new action the analysis reaches must
// go into WorkActions, or here once someone checked that the work role
// does not run it.
var apiRecords = map[audit.Action]string{
	audit.MyMailDraftCreated:     builtinCall,
	audit.MyMailSent:             builtinCall,
	audit.MyMailLabelsChanged:    builtinCall,
	audit.CalendarEventCreated:   builtinCall,
	audit.CalendarEventUpdated:   builtinCall,
	audit.CalendarEventDeleted:   builtinCall,
	audit.DriveFileCreated:       builtinCall,
	audit.DriveFileUpdated:       builtinCall,
	audit.DocumentEdited:         builtinCall,
	audit.DocumentCreated:        "documents (api requests); workflows advance queue (api): a document step, or an upkeep's missing channel document",
	audit.DocumentEditApplied:    documentTool,
	audit.DocumentEditSuggested:  documentTool,
	audit.AccountMailFailed:      "invitation mails (api: the hear of invite_mail.queued, Background invite-mails and invite-mails-failed)",
	audit.APIKeyRevoked:          "assistant run-key sweep and workflows copies round (api Background)",
	audit.AssistantAnswerStopped: "workflows advance queue and round (api) cancel an answer nothing waits for",
	audit.ChannelCreated:         "assistant tasks round (api Background) opens the direct conversation",
	audit.ChannelGroupUnlinked:   "groups and chat (api requests)",
	audit.MemberAdded:            "groups and chat (api requests); holds' export only reads it",
	audit.MemberRemoved:          "meetings transcripts and chat (api)",
	audit.ChannelPostersChanged:  "groups and chat (api requests)",
	audit.ChannelUpdated:         "groups and chat (api requests)",
	audit.ConnectorDisconnected:  "google connection renewal (api Background)",
	audit.GroupMemberAdded:       "groups (api requests)",
	audit.GroupMemberRemoved:     "groups (api requests)",
	audit.GroupUpdated:           "groups (api requests): a provider's SCIM request or an admin's adoption takes an account out of its groups",
	audit.HoldExportFinished:     "holds export queue (api)",
	audit.InteractionUpdated:     "workflows advance queue (api): an ask closes its buttons",
	audit.ImportFinished:         "imports steps queue (api)",
	audit.MeetingFeedDeleted:     "meetings transcripts (api Background)",
	audit.MessageDeleted:         "documents (api requests): deleting a document removes its thread; its retention (api) removes for good and records nothing",
	audit.MessageProposalSent:    "scheduled messages round (api Background) settles a proposal's lost send",
	audit.PollVoted:              "chat's poll round (api) and workflows advance queue (api) close an anonymous poll, as InteractionUpdated",
	audit.OAuthGrantEnded:        "meetings transcripts (api Background): a disabled account's grants end with it",
	audit.UserDisabled:           "meetings transcripts (api Background)",
	audit.WebhookPaused:          "integrations webhook pauses round (api Background)",
	audit.WorkflowCreated:        "workflows copies round (api Background); the work role only follows a copy (copies.Retiring)",
	audit.WorkflowDeleted:        "workflows drafts round (api Background) deletes the drafts nobody enabled",
	audit.WorkflowPaused:         "workflows advance queue and round (api)",
	audit.WorkflowRunCanceled:    "workflows advance queue (api) ends a run whose unconfirmed version was replaced",
	audit.WorkflowRunStarted:     "workflows triggers, round and advance queue (api)",
	audit.WorkflowStepActed:      "workflows advance queue (api)",
}

// TestTheWorkRoleRecordsOnlyItsActions holds WorkActions, which the api
// accepts from the work role, to the actions the code the work role's
// entry (internal/app.work) reaches names: through the modules' Work
// builders, what they bind and the cores they use.
func TestTheWorkRoleRecordsOnlyItsActions(t *testing.T) {
	named := workNames(t)
	for a, fns := range named {
		if !slices.Contains(WorkActions, a) && apiRecords[a] == "" {
			t.Errorf("the work role may record %s (%s), which is not in WorkActions: the api would refuse it", a, strings.Join(fns, ", "))
		}
	}
	for _, a := range WorkActions {
		if named[a] == nil {
			t.Errorf("WorkActions holds %s, which no code of the work role names", a)
		}
		if apiRecords[a] != "" {
			t.Errorf("%s is in WorkActions and apiRecords", a)
		}
	}
}

// workNames are the actions the functions the work role's entry reaches
// name, with those functions. The call graph is rapid type analysis
// refined by variable type analysis; it does not follow the runtime, the
// standard library's HTTP server or database/sql, through which it would
// reach every handler and callback of both roles.
func workNames(t *testing.T) map[audit.Action][]string {
	t.Helper()
	cfg := &packages.Config{Mode: packages.LoadAllSyntax, Context: t.Context()}
	pkgs, err := packages.Load(cfg, "github.com/data-insights-ai/aiyori/internal/app")
	if err != nil || packages.PrintErrors(pkgs) > 0 {
		t.Fatalf("load: %v", err)
	}
	prog, spkgs := ssautil.AllPackages(pkgs, ssa.InstantiateGenerics)
	prog.Build()
	root := spkgs[0].Func("work")
	if root == nil {
		t.Fatal("internal/app has no func work")
	}
	types := rta.Analyze([]*ssa.Function{root}, true)
	funcs := map[*ssa.Function]bool{}
	for f := range types.Reachable {
		funcs[f] = true
	}
	graph := vta.CallGraph(funcs, types.CallGraph)
	named := map[audit.Action][]string{}
	seen := map[*callgraph.Node]bool{}
	for q := []*callgraph.Node{graph.Nodes[root]}; len(q) > 0; q = q[1:] {
		n := q[0]
		if n == nil || seen[n] {
			continue
		}
		seen[n] = true
		for _, a := range actionsOf(n.Func) {
			named[a] = append(named[a], n.Func.String())
		}
		for _, e := range n.Out {
			if follow(e.Callee.Func) {
				q = append(q, e.Callee)
			}
		}
	}
	return named
}

// actionsOf are the audit actions fn names.
func actionsOf(fn *ssa.Function) []audit.Action {
	var as []audit.Action
	for _, b := range fn.Blocks {
		for _, in := range b.Instrs {
			for _, op := range in.Operands(nil) {
				c, ok := (*op).(*ssa.Const)
				if ok && c.Value != nil && c.Value.Kind() == constant.String &&
					c.Type().String() == "github.com/data-insights-ai/aiyori/internal/audit.Action" {
					as = append(as, audit.Action(constant.StringVal(c.Value)))
				}
			}
		}
	}
	return as
}

// follow is false for the packages through which every callback of the
// program would count as the work role's.
func follow(f *ssa.Function) bool {
	p := f.Pkg
	if p == nil && f.Origin() != nil {
		p = f.Origin().Pkg
	}
	if p == nil {
		return true
	}
	path := p.Pkg.Path()
	for _, no := range []string{"runtime", "reflect", "syscall", "sync", "os", "database/sql", "net/http"} {
		if path == no || strings.HasPrefix(path, no+"/") {
			return false
		}
	}
	return !strings.HasPrefix(path, "internal/")
}
