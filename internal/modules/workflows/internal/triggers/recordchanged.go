// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package triggers

import (
	"context"
	"errors"
	"strconv"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
)

const (
	// changeOverdue is the recordChanged change the round fires and
	// changeDocument the one documents' document.saved does; the others
	// come with memory's channel-entries.changed.
	changeOverdue  = "overdue"
	changeDocument = "documentUpdated"
	// overdueLookBack is how far back past its time the round still finds
	// an overdue entry, so downtime shorter than that misses none.
	overdueLookBack = 7 * 24 * time.Hour
	// overduePerPage is how many overdue entries of one workflow, channel
	// and kind one read returns, and overduePages how many pages a round
	// reads; the next round takes the rest.
	overduePerPage = 100
	overduePages   = 10
)

// entryTrigger is a recordChanged trigger as the engine reads it.
type entryTrigger struct {
	place          uuid.UUID
	change         string
	kind           memory.Kind
	overdueMinutes int
}

// recordTrigger reads w's trigger; false for any other kind.
func recordTrigger(w workflows.Workflow) (entryTrigger, bool) {
	prog, err := engine.Parse(w.Definition)
	if err != nil || prog.TriggerKind() != "recordChanged" {
		return entryTrigger{}, false
	}
	t := prog.Trigger()
	out := entryTrigger{place: w.ChannelID}
	out.change, _ = t["change"].(string)
	kind, _ := t["entryKind"].(string)
	out.kind = memory.Kind(kind)
	if minutes, ok := t["overdueMinutes"].(float64); ok {
		out.overdueMinutes = int(minutes)
	}
	if place, _ := t["place"].(string); place != "" {
		if id, err := uuid.Parse(place); err == nil {
			out.place = id
		}
	}
	return out, true
}

// EntryChanged starts the runs of the workflows whose recordChanged
// trigger listens in the channel and fires on what happened to the entry
// (memory's channel-entries.changed): written, changed, confirmed or
// done. It is the relay's and may run again: an entry starts one run per
// workflow and change (entryKey). Each workflow reads the entry as what
// acts for it, so it hears only where its owner reads; an event without
// an entry or a change (a removal, an erasure, retention) starts nothing.
func (s *Service) EntryChanged(ctx context.Context, channelID, entryID uuid.UUID, change string) error {
	if s.p.Entries == nil || entryID == (uuid.UUID{}) || change == "" || change == changeOverdue {
		return nil
	}
	ws, err := s.triggered(ctx, "recordChanged", channelID)
	if err != nil {
		return err
	}
	var errs []error
	for _, w := range ws {
		errs = append(errs, s.heardEntry(ctx, w, channelID, entryID, change))
	}
	return errors.Join(errs...)
}

func (s *Service) heardEntry(ctx context.Context, w workflows.Workflow, channelID, entryID uuid.UUID, change string) error {
	t, ok := recordTrigger(w)
	if !ok || t.change != change {
		return nil
	}
	as, ok, err := s.runs.ActsIn(ctx, w, channelID)
	if err != nil || !ok {
		return err
	}
	e, err := s.p.Entries.Entry(as, entryID)
	switch {
	case errors.Is(err, memory.ErrNotFound), runs.Refused(err):
		return nil
	case err != nil:
		return err
	}
	// The entry is read as it is now: a change undone meanwhile (a done
	// item reopened) starts nothing.
	if e.ChannelID != channelID || t.kind != "" && e.Kind != t.kind || !still(change, e) {
		return nil
	}
	depth, err := s.depthOf(ctx, as, e, change)
	if err != nil {
		return err
	}
	_, err = s.runs.Begin(ctx, w, workflows.Started{Trigger: "recordChanged", TriggerKey: entryKey(e, change, time.Time{}), Depth: depth, Data: entryData(e)})
	return err
}

// SavedDocument is a version of a document kept (document.saved).
type SavedDocument struct {
	ChannelID  uuid.UUID `json:"channelId"`
	DocumentID uuid.UUID `json:"documentId"`
	Version    int       `json:"version"`
	// RunDepth is the highest depth of the runs that wrote in it, nil when
	// none did; WorkflowID the workflow that alone changed it.
	RunDepth   *int      `json:"runDepth"`
	WorkflowID uuid.UUID `json:"workflowId"`
}

// DocumentSaved starts the runs of the workflows whose recordChanged
// trigger listens in the channel for documents. Like EntryChanged it is the
// relay's and each workflow reads the document as what acts for it: a
// version starts one run per workflow, one deeper than the runs that wrote
// in it, and none of the workflow that alone changed it
// (docs/explanation/workflows.md, "Loops").
func (s *Service) DocumentSaved(ctx context.Context, d SavedDocument) error {
	if s.p.Documents == nil || d.DocumentID == (uuid.UUID{}) {
		return nil
	}
	ws, err := s.triggered(ctx, "recordChanged", d.ChannelID)
	if err != nil {
		return err
	}
	var errs []error
	for _, w := range ws {
		if t, ok := recordTrigger(w); ok && t.change == changeDocument && w.ID != d.WorkflowID {
			errs = append(errs, s.heardDocument(ctx, w, d))
		}
	}
	return errors.Join(errs...)
}

func (s *Service) heardDocument(ctx context.Context, w workflows.Workflow, saved SavedDocument) error {
	as, ok, err := s.runs.ActsIn(ctx, w, saved.ChannelID)
	if err != nil || !ok {
		return err
	}
	d, err := s.p.Documents.Document(as, saved.DocumentID)
	switch {
	case errors.Is(err, documents.ErrNotFound), runs.Refused(err):
		return nil // deleted meanwhile, or not the owner's to read
	case err != nil:
		return err
	}
	if d.ChannelID != saved.ChannelID {
		return nil
	}
	depth := 0
	if saved.RunDepth != nil {
		depth = *saved.RunDepth + 1
	}
	_, err = s.runs.Begin(ctx, w, workflows.Started{
		Trigger: "recordChanged", TriggerKey: "document:" + d.ID.String() + ":" + strconv.Itoa(saved.Version), Depth: depth,
		Data: map[string]string{
			"trigger.document": d.ID.String(), "trigger.message": d.MessageID.String(), "trigger.place": d.ChannelID.String(),
		},
	})
	return err
}

// still reports whether e still shows change.
func still(change string, e memory.Entry) bool {
	switch change {
	case "confirmed":
		return e.State == memory.StateConfirmed
	case "done":
		return e.Closed()
	}
	return true
}

// depthOf is the depth of the run an entry's change starts: an entry a
// workflow's run wrote, or an assistant answering for one, fires one
// deeper than that run (docs/explanation/workflows.md, "Loops"), so a workflow that records
// what it hears ends at the depth limit. A person's change, and an
// assistant's answer no workflow asked, start afresh. as reads the answer.
func (s *Service) depthOf(ctx, as context.Context, e memory.Entry, change string) (int, error) {
	if change != "written" {
		return 0, nil
	}
	runID := e.By.RunID
	switch e.By.Kind {
	case memory.ByWorkflow:
	case memory.ByAssistant:
		m, err := s.p.Chat.Message(as, e.By.RunID)
		switch {
		case runs.Refused(err):
			return 1, nil // an answer gone: deeper, to be safe
		case err != nil:
			return 0, err
		}
		if runID = m.Answer.WorkflowRun; runID == (uuid.UUID{}) {
			return 0, nil
		}
	default:
		return 0, nil
	}
	return s.below(ctx, runID)
}

// below is the depth of a run that what runID's run did starts: one
// deeper; one that is gone counts as the first.
func (s *Service) below(ctx context.Context, runID uuid.UUID) (int, error) {
	r, err := s.p.Store.Run(ctx, runID)
	switch {
	case errors.Is(err, workflows.ErrNotFound):
		return 1, nil
	case err != nil:
		return 0, err
	}
	return r.Depth + 1, nil
}

// entryKey is the trigger key of an entry's change: written and confirmed
// happen once to an entry, done once per closing, a change once per
// version, and overdue once per due time.
func entryKey(e memory.Entry, change string, due time.Time) string {
	key := "entry:" + e.ID.String() + ":" + change
	switch change {
	case "done":
		key += ":" + e.ClosedAt.UTC().Format(time.RFC3339Nano)
	case "changed":
		key += ":" + e.UpdatedAt.UTC().Format(time.RFC3339Nano)
	case changeOverdue:
		key += ":" + due.UTC().Format(time.RFC3339)
	}
	return key
}

// entryData are the trigger's values of e: ids, its kind and times,
// never its text, which a step reads when it uses it (entryText), so the
// run keeps no copy beside retention, erasure and holds (docs/explanation/workflows.md,
// "Messages are read, not copied"). An id it lacks (an owner, a message
// deleted since) is left out.
func entryData(e memory.Entry) map[string]string {
	data := map[string]string{
		"trigger.entry": e.ID.String(), "trigger.place": e.ChannelID.String(),
		"trigger.entryKind": string(e.Kind), "trigger.inEffect": strconv.FormatBool(e.InEffect()),
	}
	if e.MessageID != (uuid.UUID{}) {
		data["trigger.message"] = e.MessageID.String()
	}
	if e.OwnerID != (uuid.UUID{}) {
		data["trigger.owner"] = e.OwnerID.String()
	}
	if !e.DueAt.IsZero() {
		data["trigger.due"] = e.DueAt.UTC().Format(time.RFC3339)
	}
	return data
}

// fireOverdue starts a run of each recordChanged trigger on overdue
// entries per entry still open overdueMinutes after its time: what an
// event rule of kind question or actionItem reminded of. Every replica's
// round asks; the trigger key starts one run per entry and due time.
func (s *Service) fireOverdue(ctx context.Context, now time.Time) error {
	if s.p.Entries == nil {
		return nil
	}
	var errs []error
	var after uuid.UUID
	for {
		ws, err := s.p.Store.TriggeredEverywhere(ctx, "recordChanged", after, maxPerRound)
		if err != nil {
			return errors.Join(append(errs, err)...)
		}
		for _, w := range ws {
			if t, ok := recordTrigger(w.Workflow); ok && t.change == changeOverdue {
				errs = append(errs, s.overdueOf(ctx, w, t, now))
			}
		}
		if len(ws) < maxPerRound {
			return errors.Join(errs...)
		}
		after = ws[len(ws)-1].ID
	}
}

// overdueOf starts w's runs for the entries overdue in each of its places:
// its trigger's channel, or every channel a workspace workflow's label is
// on and where it did not pause.
func (s *Service) overdueOf(ctx context.Context, w workflows.Armed, t entryTrigger, now time.Time) error {
	places := []uuid.UUID{t.place}
	if w.Workspace() {
		if s.p.Labels == nil {
			return nil
		}
		var err error
		if places, err = s.p.Labels.Places(ctx, w.LabelID); err != nil {
			return err
		}
	}
	var errs []error
	for _, channelID := range places {
		errs = append(errs, s.overdueIn(ctx, w.InChannel(channelID), t, channelID, w.Since, now))
	}
	return errors.Join(errs...)
}

func (s *Service) overdueIn(ctx context.Context, w workflows.Workflow, t entryTrigger, channelID uuid.UUID, since, now time.Time) error {
	if w.Workspace() {
		if paused, err := s.p.Store.PausedIn(ctx, w.ID, channelID); err != nil || paused {
			return err
		}
		// Resumed here after a pause: what fell due while paused fires
		// nothing, as when the whole workflow is enabled again.
		resumed, err := s.p.Store.ResumedIn(ctx, w.ID, channelID)
		if err != nil {
			return err
		}
		if resumed.After(since) {
			since = resumed
		}
	}
	if _, ok, err := s.runs.ActsIn(ctx, w, channelID); err != nil || !ok {
		return err
	}
	kinds := []memory.Kind{memory.KindQuestion, memory.KindActionItem}
	if t.kind != "" {
		kinds = []memory.Kind{t.kind}
	}
	// An entry fires when its time plus the minutes passed after the
	// workflow was enabled: one overdue while it was off fires nothing, as
	// a schedule's missed time does not, and downtime of the api shorter
	// than the look-back misses none.
	minutes := time.Duration(t.overdueMinutes) * time.Minute
	to := now.Add(-minutes)
	from := to.Add(-overdueLookBack)
	if armed := since.Add(-minutes); armed.After(from) {
		from = armed
	}
	var errs []error
	for _, kind := range kinds {
		errs = append(errs, s.overdueOfKind(ctx, w, channelID, kind, from, to))
	}
	return errors.Join(errs...)
}

// overdueOfKind starts w's runs for the overdue entries of one kind, page
// by page: entries that started a run before stay overdue until they are
// done, so the round pages past them, at most overduePages.
func (s *Service) overdueOfKind(ctx context.Context, w workflows.Workflow, channelID uuid.UUID, kind memory.Kind, from, to time.Time) error {
	var errs []error
	var after uuid.UUID
	for range overduePages {
		due, err := s.p.Entries.FollowUpsDue(ctx, channelID, kind, from, to, after, overduePerPage)
		if err != nil {
			return errors.Join(append(errs, err)...)
		}
		for _, e := range due {
			st := workflows.Started{Trigger: "recordChanged", TriggerKey: entryKey(e, changeOverdue, timeOf(e)), Data: entryData(e)}
			_, err := s.runs.Begin(ctx, w, st)
			errs = append(errs, err)
		}
		if len(due) < overduePerPage {
			break
		}
		after = due[len(due)-1].ID
	}
	return errors.Join(errs...)
}

// timeOf is when an entry's overdue minutes count from: an action item's
// due date, a question's confirmation, or its creation when it took
// effect at once (memory's FollowUpsDue).
func timeOf(e memory.Entry) time.Time {
	switch {
	case e.Kind == memory.KindActionItem:
		return e.DueAt
	case !e.ConfirmedAt.IsZero():
		return e.ConfirmedAt
	}
	return e.CreatedAt
}
