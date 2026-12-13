// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package auditing

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"time"
	"uuid"

	kitoutbox "github.com/bds421/rho-kit/infra/outbox/postgres/v2"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	rhooutbox "github.com/bds421/rho-kit/infra/v2/outbox"
	kitauditlog "github.com/bds421/rho-kit/observability/v2/auditlog"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/app/migrations"
	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The route of a handed-over entry in the handover outbox.
const (
	handedTopic = "audit"
	handedType  = "audit.handed"
)

// HandoverAttempts is how often the audit relay tries an entry before it
// marks it failed; the last failure counts as a dropped entry.
const HandoverAttempts = 10

// WorkActions are the actions the work role records: what its jobs do as
// assistants (answers, tool and connector calls, scripts) and a
// connector's skills import with the skills it creates or replaces.
// Imports, hold exports and a task's direct conversation are the api's.
// The work role hands over only these, and the api chains only these, so
// a taken-over work role cannot state that someone changed a membership,
// a role or a hold. TestTheWorkRoleRecordsOnlyItsActions holds the list
// to the code the work role reaches.
var WorkActions = []audit.Action{
	audit.AssistantAnswered, audit.AssistantObserved, audit.AssistantToolCalled,
	audit.SkillRead, audit.SkillProposalCreated, audit.ConnectorCalled,
	audit.CommandRun, audit.SkillScriptRun, audit.BrowserRun,
	audit.ConnectorSkillsImported, audit.SkillCreated, audit.SkillReplaced,
}

// runActions are the work actions of an assistant's run: each names its
// run (audit.Run), by which the api checks its actor and asker.
var runActions = []audit.Action{
	audit.AssistantAnswered, audit.AssistantObserved, audit.AssistantToolCalled,
	audit.SkillRead, audit.SkillProposalCreated, audit.ConnectorCalled,
	audit.CommandRun, audit.SkillScriptRun, audit.BrowserRun,
}

// HandoverTable is the outbox in which the work role hands its entries to
// the api (migrations.AuditHandoverSchema), apart from the outbox of live
// events and notifications; opts add to its schema.
func HandoverTable(pool *pgxbackend.Pool, opts ...kitoutbox.Option) *kitoutbox.Store {
	return kitoutbox.NewWithOptions(pool.Pool(), append([]kitoutbox.Option{kitoutbox.WithSchema(migrations.AuditHandoverSchema)}, opts...)...)
}

// Handover is how the work role records: it holds no chain key, so a
// taken-over work role cannot seal an entry itself (ADR 0011). Each entry
// goes into the handover outbox (HandoverTable), whose relay in the api
// hands it to Receiver. A success inside a transaction is written in it,
// so it commits with the change, as the api's own entries do; a refusal
// or failure is written once the transaction ended, so a rollback keeps
// it; outside a transaction it is written in one of its own. An action
// not in WorkActions is not handed over. An entry not handed over, other
// than in its change's transaction, is logged and counted
// (DroppedEntries), never the caller's failure.
func Handover(pool *pgxbackend.Pool, events *outbox.Writer, logger *slog.Logger) func(context.Context, audit.Handed) error {
	return func(ctx context.Context, h audit.Handed) error {
		if !slices.Contains(WorkActions, h.Entry.Action) {
			return dropped(fmt.Errorf("%s is no action of the work role (auditing.WorkActions)", h.Entry.Action))
		}
		payload, err := json.Marshal(h)
		if err != nil {
			return dropped(fmt.Errorf("encode the audit entry: %w", err))
		}
		e := outbox.Entry{Topic: handedTopic, Key: handedTopic, Type: handedType, Payload: payload}
		if _, inTx := pgxbackend.TxFromContext(ctx); !inTx {
			return dropped(writeAlone(ctx, pool, events, e))
		}
		if cmp.Or(h.Entry.Outcome, audit.OutcomeSuccess) == audit.OutcomeSuccess {
			return events.Write(ctx, e) // fails the change's transaction, as an append there did
		}
		queued := pgxbackend.AfterEnd(ctx, func(ctx context.Context, _ bool) error {
			if err := dropped(writeAlone(ctx, pool, events, e)); err != nil {
				logger.LogAttrs(ctx, slog.LevelError, "audit entry lost", slog.String("action", string(h.Entry.Action)),
					slog.String("target", h.Entry.Target), slog.Any("error", err))
			}
			return nil // the transaction's own outcome stands
		})
		if !queued { // a transaction the caller began (pgxbackend.WithTx)
			return dropped(writeAlone(ctx, pool, events, e))
		}
		return nil
	}
}

// dropped counts err, if any, as a dropped entry (AuditEntryDropped).
func dropped(err error) error {
	if err != nil {
		DroppedEntries().Inc()
	}
	return err
}

// writeAlone writes e in a transaction of its own, apart from any ctx
// carries.
func writeAlone(ctx context.Context, pool *pgxbackend.Pool, events *outbox.Writer, e outbox.Entry) error {
	tx, err := pool.Pool().Begin(ctx)
	if err != nil {
		return fmt.Errorf("hand over an audit entry: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }() // a no-op after the commit
	if err := events.Write(pgxbackend.WithTx(ctx, tx), e); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Kinds names the kind of each id that is an account (identity.Service.Kinds).
type Kinds func(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error)

// Receiver chains the entries the work role hands over (Handover) into the
// api's audit log; the audit relay calls it. The work role acts as
// assistants and runs the jobs people asked for, but never as a person,
// and whom it says it acted for is checked (asWork): an entry of an
// assistant's run names the run's assistant and asker from the assistant
// module's records (audit.Runs), and any other entry names no person;
// the starter of an import, a skills import or a hold export is in the
// api's own entry of the same target. An entry that stated otherwise is
// chained as the records have it, and counted (DroppedEntries).
// Its other details are the work role's statement and say so
// (audit.HandedBy); Accept seals it at the api's time and without an API
// key. Each entry takes its outbox entry's id, so the relay trying it
// again after a lost mark does not chain it twice.
//
// An entry it cannot read, of an action not in WorkActions, of an unknown
// outcome, or that rho-kit's log rejects for good
// (auditlog.ErrInvalidEvent), is refused: logged and counted
// (DroppedEntries), not tried again. One that still fails on its last
// attempt (HandoverAttempts) is counted the same way.
type Receiver struct {
	Audits *audit.Service
	Kinds  Kinds
	// Chained answers whether an entry of that id is in the log.
	Chained func(ctx context.Context, id string) (bool, error)
	// Grace is how long after its run's grant ended an entry of the run
	// is still its run's: the relay's retries (Config.HandoverGrace).
	Grace time.Duration
	// Now is the clock; nil for time.Now.
	Now    func() time.Time
	Logger *slog.Logger
}

// ChainedIn answers Receiver.Chained from the audit log on pool.
func ChainedIn(pool *pgxbackend.Pool) func(context.Context, string) (bool, error) {
	return func(ctx context.Context, id string) (bool, error) {
		var one int
		err := pool.Pool().QueryRow(ctx, "SELECT 1 FROM audit.audit_log_events WHERE id = $1", id).Scan(&one)
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return err == nil, err
	}
}

// Publish implements rhooutbox.Publisher.
func (r Receiver) Publish(ctx context.Context, e rhooutbox.Entry) error {
	err := r.publish(ctx, e)
	if err != nil && e.Attempts+1 >= HandoverAttempts { // the relay marks it failed
		DroppedEntries().Inc()
		r.Logger.LogAttrs(ctx, slog.LevelError, "audit entry lost", slog.String("outbox", e.ID.String()), slog.Any("error", err))
	}
	return err
}

func (r Receiver) publish(ctx context.Context, e rhooutbox.Entry) error {
	var h audit.Handed
	if err := json.Unmarshal(e.Payload, &h); err != nil {
		return r.refuse(ctx, e, h, fmt.Errorf("unreadable: %w", err))
	}
	if !slices.Contains(WorkActions, h.Entry.Action) {
		return r.refuse(ctx, e, h, errors.New("no action of the work role"))
	}
	if !slices.Contains([]audit.Outcome{"", audit.OutcomeSuccess, audit.OutcomeFailure, audit.OutcomeDenied}, h.Entry.Outcome) {
		return r.refuse(ctx, e, h, fmt.Errorf("unknown outcome %q", h.Entry.Outcome))
	}
	id := e.ID.String()
	if done, err := r.Chained(ctx, id); err != nil || done {
		return err // chained before the relay lost its mark, or tried again
	}
	why, err := r.asWork(ctx, &h)
	if err != nil {
		return err // the relay tries again
	}
	if why != "" { // chained as the api's records have it, and counted
		DroppedEntries().Inc()
		r.Logger.LogAttrs(ctx, slog.LevelError, "audit: corrected an entry the work role handed over",
			slog.String("outbox", id), slog.String("action", string(h.Entry.Action)), slog.String("why", why))
	}
	err = r.Audits.Accept(ctx, id, h)
	if errors.Is(err, kitauditlog.ErrInvalidEvent) {
		return r.refuse(ctx, e, h, err)
	}
	return err
}

// asWork keeps of who acted and who asked only what the api's own records
// name. An entry of an assistant's run (runActions, audit.Run) whose run
// the api granted (audit.Runs) takes the run's assistant as its actor and
// its asker as requestedBy, if it belongs to that run and came in time
// (ofRun). Any other entry keeps an assistant as its actor and names no
// person. why says what the work role stated that the records do not.
func (r Receiver) asWork(ctx context.Context, h *audit.Handed) (why string, err error) {
	stated := h.Entry.Details[audit.RequestedBy]
	run := h.Entry.Details[audit.Run]
	h.Entry.Details = maps.Clone(h.Entry.Details)
	for _, ours := range []string{audit.RequestedBy, audit.RunUnverified, audit.Woken} { // the api's to set
		delete(h.Entry.Details, ours)
	}
	if !slices.Contains(runActions, h.Entry.Action) || run == "" {
		delete(h.Entry.Details, audit.Run)
	} else if why, granted, err := r.ofRun(ctx, h, run, stated); err != nil || granted {
		return why, err
	}
	actor := h.Entry.Actor
	if actor == (uuid.UUID{}) {
		return "", nil
	}
	kinds, err := r.Kinds(ctx, []uuid.UUID{actor})
	if err != nil {
		return "", err
	}
	if kinds[actor] != identity.KindAssistant {
		h.Entry.Actor = uuid.UUID{}
	}
	return "", nil
}

// ofRun sets h's actor and requestedBy from the api's grant of run;
// granted is false for a run without one, which no person asked through
// the api (an observer's, an event rule's): the run it named stays as
// audit.RunUnverified. An entry that names another assistant or
// conversation than its run's, that its target does not tie to the run
// (runTargets), or that comes later than the run could act plus Grace,
// names neither. A woken run's entry keeps its assistant and names no
// asker, only audit.Woken.
func (r Receiver) ofRun(ctx context.Context, h *audit.Handed, run, stated string) (why string, granted bool, err error) {
	id, err := uuid.Parse(run)
	if err != nil {
		h.Entry.Actor = uuid.UUID{}
		return "names no run", true, nil
	}
	asked, err := r.Audits.RunOf(ctx, id)
	if errors.Is(err, audit.ErrNoRun) {
		delete(h.Entry.Details, audit.Run)
		h.Entry.Details[audit.RunUnverified] = run
		return "", false, nil
	}
	if err != nil {
		return "", true, err // the relay tries again
	}
	switch {
	case h.Entry.Actor != asked.Assistant:
		why = "names another assistant than its run's"
	case h.Entry.Details["channel"] != asked.Channel.String():
		why = "names another conversation than its run's"
	case !runTargets[h.Entry.Action](h.Entry, id, asked):
		why = "its target is not its run's"
	case r.now().After(asked.Until.Add(r.Grace)):
		why = "came after its run could act"
	}
	if why != "" {
		h.Entry.Actor = uuid.UUID{}
		return why, true, nil
	}
	if asked.Woken { // its task is the work role's word: an admin follows it by hand
		h.Entry.Details[audit.Woken] = cmp.Or(maybeID(asked.WokenFrom), "unknown")
		return "", true, nil
	}
	h.Entry.Details[audit.RequestedBy] = asked.Asker.String()
	if stated != "" && stated != asked.Asker.String() {
		return "names another person as who asked than its run", true, nil
	}
	return "", true, nil
}

// runTargets ties each run action's entry to its run: an answer's target
// is its reply (the run's id) or, for a slash command, the run's
// conversation; a sandbox's names the run's assistant or reply; the
// others name their run's conversation (checked by ofRun) and nothing of
// the run in their target.
var runTargets = map[audit.Action]func(e audit.Entry, run uuid.UUID, asked audit.AskedRun) bool{
	audit.AssistantAnswered: func(e audit.Entry, run uuid.UUID, asked audit.AskedRun) bool {
		return e.Target == "messages/"+run.String() || e.Target == "channels/"+asked.Channel.String()
	},
	audit.AssistantObserved:    func(audit.Entry, uuid.UUID, audit.AskedRun) bool { return true },
	audit.AssistantToolCalled:  func(audit.Entry, uuid.UUID, audit.AskedRun) bool { return true },
	audit.SkillRead:            func(audit.Entry, uuid.UUID, audit.AskedRun) bool { return true },
	audit.SkillProposalCreated: func(audit.Entry, uuid.UUID, audit.AskedRun) bool { return true },
	audit.ConnectorCalled:      func(audit.Entry, uuid.UUID, audit.AskedRun) bool { return true },
	audit.CommandRun:           sandboxOf,
	audit.BrowserRun:           sandboxOf,
	audit.SkillScriptRun: func(e audit.Entry, run uuid.UUID, _ audit.AskedRun) bool {
		return e.Details["reply"] == run.String()
	},
}

// sandboxOf ties a workspace command or browser run to its run: its
// target is the run's assistant and its reply the run's.
func sandboxOf(e audit.Entry, run uuid.UUID, asked audit.AskedRun) bool {
	return e.Target == "assistants/"+asked.Assistant.String() && e.Details["reply"] == run.String()
}

func (r Receiver) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// refuse drops an entry the api will not chain, where monitoring sees it
// (AuditEntryDropped).
func (r Receiver) refuse(ctx context.Context, e rhooutbox.Entry, h audit.Handed, why error) error {
	DroppedEntries().Inc()
	r.Logger.LogAttrs(ctx, slog.LevelError, "audit: refused an entry the work role handed over",
		slog.String("outbox", e.ID.String()), slog.String("action", string(h.Entry.Action)), slog.Any("error", why))
	return nil
}

// maybeID is id as text, empty for the zero id.
func maybeID(id uuid.UUID) string {
	if id == (uuid.UUID{}) {
		return ""
	}
	return id.String()
}
