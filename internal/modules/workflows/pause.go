// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Pause disables a workflow for the engine, with no caller: its owner
// lost the rights a step needs, or its runs failed in a row (docs/explanation/workflows.md,
// "Identity", "Limits"). The owner stays, so whoever enables it again
// takes it over; a workflow changed meanwhile is left as it is. The
// owner is told, once per reason and day; when it is the owner who is lost, so are the
// channel's other owners, any of whom may take the workflow over.
//
// A workspace workflow, which comes as it ran in one channel
// (Workflow.InChannel), pauses in that channel only for what is the
// channel's (pausesInChannel): its other channels go on. It has no owner
// to tell; the channel's list shows the pause. at is when the cause
// happened, before it was counted: an admin's resume there since wins.
func (s *Service) Pause(ctx context.Context, w Workflow, reason string, at time.Time) error {
	if !w.Enabled {
		return nil
	}
	if pausesInChannel(w, reason) {
		return s.pauseIn(ctx, w, reason, at)
	}
	channelID := w.ChannelID
	if w.Workspace() {
		w.ChannelID = uuid.UUID{} // as stored
	}
	next := w
	next.Enabled, next.UpdatedAt, next.PausedReason = false, s.p.Now(), reason
	ev, err := s.eventOf(ctx, next)
	if err != nil {
		return err
	}
	ev.Notices = PausedNotice(w, reason, next.UpdatedAt)
	if reason == ErrorOwnerLost && w.ChannelID != (uuid.UUID{}) {
		owners, err := s.p.Chat.OwnerIDs(ctx, w.ChannelID)
		if err != nil {
			return err
		}
		ev.Notices = append(ev.Notices, ownerLostNotices(w, owners, next.UpdatedAt)...)
	}
	if ev.Notices, err = s.ToLiving(ctx, ev.Notices); err != nil {
		return err
	}
	err = s.p.Store.Update(ctx, next, w, false, uuid.UUID{}, ev)
	if errors.Is(err, ErrConflict) || errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	s.recordPause(ctx, w, channelID, reason)
	return nil
}

// pausesInChannel reports whether reason pauses a workspace workflow in
// the run's channel alone: what is that channel's (its billing, limits,
// runs failing there, the place lost, its form deleted) and not the workflow's own (its
// account disabled, a step kind the policy no longer allows).
func pausesInChannel(w Workflow, reason string) bool {
	return w.Workspace() && w.ChannelID != (uuid.UUID{}) && reason != ErrorAccountLost && reason != ErrorNotAllowed
}

// pauseIn pauses a workspace workflow in the channel w ran in, unless it
// was resumed there at or after at.
func (s *Service) pauseIn(ctx context.Context, w Workflow, reason string, at time.Time) error {
	paused, err := s.p.Store.PauseIn(ctx, w.ID, w.ChannelID, reason, at, eventOf(w))
	if err != nil || !paused {
		return err
	}
	s.recordPause(ctx, w, w.ChannelID, reason)
	return nil
}

// ResumeIn resumes a workspace workflow in one channel it paused in alone
// (pauseIn), for an admin who reads the channel: it runs there again, its
// failed runs in a row there counted from now, and its other channels
// stay as they are. A channel it is not paused in is left so. A channel's
// workflow pauses as a whole, and enabling it resumes it; a workflow whose
// account an admin disabled stays paused, as enabling it is refused.
func (s *Service) ResumeIn(ctx context.Context, id, channelID uuid.UUID) (Workflow, error) {
	w, p, manage, err := s.read(ctx, id)
	switch {
	case err != nil:
		return Workflow{}, err
	case manage != nil:
		return Workflow{}, manage
	case !w.Workspace():
		return Workflow{}, fmt.Errorf("%w: a channel's workflow pauses as a whole; enable it", ErrConflict)
	}
	if _, _, err := s.reader(ctx, channelID); err != nil {
		return Workflow{}, err
	}
	if err := s.usableAccount(ctx, w); err != nil {
		return Workflow{}, err
	}
	here := w.InChannel(channelID)
	resumed, err := s.p.Store.ResumeIn(ctx, id, channelID, s.p.Now(), eventOf(here))
	if err != nil {
		return Workflow{}, err
	}
	if resumed {
		s.p.Audit.Record(ctx, audit.Entry{
			Action: audit.WorkflowEnabled, Target: "workflows/" + id.String(), Actor: p.UserID, KeyID: p.KeyID,
			Outcome: audit.OutcomeSuccess, Details: map[string]string{"channelId": channelID.String()},
		})
	}
	here.Manageable = true
	return here, nil
}

func (s *Service) recordPause(ctx context.Context, w Workflow, channelID uuid.UUID, reason string) {
	s.m.Pauses.WithLabelValues(reason).Inc()
	s.p.Audit.Record(ctx, audit.Entry{
		Action: audit.WorkflowPaused, Target: "workflows/" + w.ID.String(), Outcome: audit.OutcomeSuccess,
		Details: map[string]string{"channelId": channelID.String(), "reason": reason},
	})
}

// The notices a workflow's owner gets (docs/explanation/workflows.md, "Audit and
// observability"): a paused workflow and a failed run, once per cause and
// day. They go with the change that causes them, in its transaction.
const (
	// SourceWorkflowPaused tells the owner that the engine paused their
	// workflow, until someone enables it again. The channel's other
	// owners hear it too when it paused because its owner is lost.
	SourceWorkflowPaused notify.Source = "workflowPaused"
	// SourceWorkflowRunFailed tells the owner that a run of their workflow
	// failed.
	SourceWorkflowRunFailed notify.Source = "workflowRunFailed"
	// SourceWorkflowConfirm asks whoever confirms a workflow's calls to
	// confirm a version written with an API key, whose calls wait for it.
	SourceWorkflowConfirm notify.Source = "workflowConfirm"
	// SubjectWorkflow is the subject kind of both: the workflow.
	SubjectWorkflow = "workflow"
	// PauseFailures is why a workflow paused after the policy's failed
	// runs in a row; the others are the error codes ownerLost, placeLost,
	// formDeleted, accountLost, agentLost, agentNotMember, assistantsOff,
	// agentLimit and stepNotAllowed.
	PauseFailures = "failures"
)

// pausedLines are the push texts of a pause by its reason.
var pausedLines = map[string]notify.Line{
	PauseFailures: {
		"en": "A workflow paused in {place} after too many failed runs in a row",
		"de": "Ein Workflow wurde in {place} nach zu vielen fehlgeschlagenen Läufen in Folge pausiert",
		"es": "Un flujo de trabajo se pausó en {place} tras demasiadas ejecuciones fallidas seguidas",
	},
	ErrorOwnerLost: {"en": "A workflow you own paused: you can no longer reach its channel",
		"de": "Ein Workflow, der Ihnen gehört, wurde pausiert: Sie erreichen seinen Kanal nicht mehr",
		"es": "Un flujo de trabajo suyo se pausó: ya no puede acceder a su canal"},
	ErrorPlaceLost: {"en": "A workflow paused in {place}: its owner no longer reaches a place it posts to",
		"de": "Ein Workflow wurde in {place} pausiert: Die Person, der er gehört, erreicht einen Ort nicht mehr, an den er schreibt",
		"es": "Un flujo de trabajo se pausó en {place}: su propietario ya no llega a un lugar donde publica"},
	ErrorFormDeleted: {"en": "A workflow paused in {place}: someone deleted the form it keeps there",
		"de": "Ein Workflow wurde in {place} pausiert: Jemand hat das Formular gelöscht, das er dort bereithält",
		"es": "Un flujo de trabajo se pausó en {place}: alguien eliminó el formulario que mantiene allí"},
	ErrorAccountLost: {"en": "A workflow paused in {place}: an admin disabled its account",
		"de": "Ein Workflow wurde in {place} pausiert: Ein Admin hat sein Konto deaktiviert",
		"es": "Un flujo de trabajo se pausó en {place}: un administrador desactivó su cuenta"},
	ErrorAgentLost: {"en": "A workflow paused in {place}: its agent is switched off or may no longer answer",
		"de": "Ein Workflow wurde in {place} pausiert: Sein Agent ist deaktiviert oder darf nicht mehr antworten",
		"es": "Un flujo de trabajo se pausó en {place}: su agente está desactivado o ya no puede responder"},
	ErrorAgentNotMember: {"en": "A workflow paused in {place}: its agent is not a member where a step asks it",
		"de": "Ein Workflow wurde in {place} pausiert: Sein Agent ist dort, wo ein Schritt ihn fragt, kein Mitglied",
		"es": "Un flujo de trabajo se pausó en {place}: su agente no es miembro del lugar donde un paso lo consulta"},
	ErrorAssistantsOff: {"en": "A workflow paused in {place}: assistants are off where a step asks one",
		"de": "Ein Workflow wurde in {place} pausiert: Dort, wo ein Schritt einen Assistenten fragt, sind Assistenten ausgeschaltet",
		"es": "Un flujo de trabajo se pausó en {place}: los asistentes están desactivados donde un paso consulta a uno"},
	ErrorAgentLimit: {"en": "A workflow paused in {place}: a limit or billing stopped its agent",
		"de": "Ein Workflow wurde in {place} pausiert: Ein Limit oder die Abrechnung hat seinen Agenten gestoppt",
		"es": "Un flujo de trabajo se pausó en {place}: un límite o la facturación detuvo a su agente"},
	ErrorNotAllowed: {"en": "A workflow paused in {place}: the workspace's policy no longer allows one of its steps",
		"de": "Ein Workflow wurde in {place} pausiert: Die Richtlinie des Arbeitsbereichs erlaubt einen seiner Schritte nicht mehr",
		"es": "Un flujo de trabajo se pausó en {place}: la política del espacio de trabajo ya no permite uno de sus pasos"},
}

// orphanedLine is the push text of a pause to the channel's other owners.
var orphanedLine = notify.Line{
	"en": "A workflow paused in {place}: its owner can no longer act there",
	"de": "Ein Workflow wurde in {place} pausiert: Die Person, der er gehört, kann dort nicht mehr handeln",
	"es": "Un flujo de trabajo se pausó en {place}: su propietario ya no puede actuar allí",
}

var failedLine = notify.Line{
	"en": "A workflow run failed in {place}",
	"de": "Ein Workflow-Lauf ist in {place} fehlgeschlagen",
	"es": "Una ejecución de un flujo de trabajo falló en {place}",
}

// lostLine is the push text of a run that failed because its owner can
// no longer reach the workflow's channel.
var lostLine = notify.Line{
	"en": "A run of a workflow you own failed: you can no longer reach its channel",
	"de": "Ein Lauf eines Workflows, der Ihnen gehört, ist fehlgeschlagen: Sie erreichen seinen Kanal nicht mehr",
	"es": "Una ejecución de un flujo de trabajo suyo falló: ya no puede acceder a su canal",
}

// The push texts of a person's own workflow, which has no channel to name.
var (
	reviewLine = notify.Line{
		"en": "A recurring task of yours became a workflow: check it, then enable it",
		"de": "Eine wiederkehrende Aufgabe von Ihnen wurde zu einem Workflow: Prüfen Sie ihn und aktivieren Sie ihn dann",
		"es": "Una tarea recurrente suya se convirtió en un flujo de trabajo: revíselo y luego actívelo",
	}
	ownPausedLine = notify.Line{
		"en": "One of your workflows paused",
		"de": "Einer Ihrer Workflows wurde pausiert",
		"es": "Uno de sus flujos de trabajo se pausó",
	}
	ownFailedLine = notify.Line{
		"en": "A run of one of your workflows failed",
		"de": "Ein Lauf eines Ihrer Workflows ist fehlgeschlagen",
		"es": "Una ejecución de uno de sus flujos de trabajo falló",
	}
)

// PausedNotice tells w's owner that the engine paused w for reason at;
// none when w has no owner. The same workflow, reason and day make the
// same request, which reaches the owner once.
func PausedNotice(w Workflow, reason string, at time.Time) []notify.Request {
	line, ok := pausedLines[reason]
	if !ok {
		line = pausedLines[PauseFailures]
	}
	if w.Personal() {
		line = ownPausedLine
	}
	if reason == ErrorReview {
		line = reviewLine
	}
	return notice(w, SourceWorkflowPaused, reason, "workflowPaused "+reason, line, at)
}

// ownerLostNotices tell the owners of w's channel but w's own, who can no
// longer act there, that it paused and waits for one of them.
func ownerLostNotices(w Workflow, owners []uuid.UUID, at time.Time) []notify.Request {
	var out []notify.Request
	for _, o := range owners {
		if o == w.OwnerID {
			continue
		}
		out = append(out, notify.Request{
			ID:         notify.DerivedID(w.ID, "workflowPaused orphaned "+at.UTC().Format(time.DateOnly), o),
			ChannelID:  w.ChannelID,
			Recipients: []notify.Recipient{{UserID: o, Source: SourceWorkflowPaused}},
			Subject:    notify.Subject{Kind: SubjectWorkflow, ID: w.ID},
			Line:       orphanedLine,
		})
	}
	return out
}

// ToLiving are the requests of notices, each to one person, whose person
// was not erased: a deletion clears their notifications once, and a later
// one would stay. A disabled person, who may come back, is told.
func (s *Service) ToLiving(ctx context.Context, notices []notify.Request) ([]notify.Request, error) {
	var ids []uuid.UUID
	for _, n := range notices {
		ids = append(ids, n.Recipients[0].UserID)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	known, err := s.p.Accounts.AccountsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	erased := identity.ErasedAmong(ids, known)
	return slices.DeleteFunc(notices, func(n notify.Request) bool { return slices.Contains(erased, n.Recipients[0].UserID) }), nil
}

// RunFailedNotice tells w's owner that a run of w failed with code at,
// once per workflow, code and day.
func RunFailedNotice(w Workflow, code string, at time.Time) []notify.Request {
	line := failedLine
	if code == ErrorOwnerLost {
		line = lostLine
	}
	if w.Personal() {
		line = ownFailedLine
	}
	return notice(w, SourceWorkflowRunFailed, code, "workflowRunFailed "+code, line, at)
}

// notice is the request to w's owner. When the cause is that the owner
// can no longer reach w's channel (ownerLost), it is of no conversation:
// notify tells a person of a conversation only while they may read it,
// so one in the channel would never arrive. It names neither the channel
// nor the workflow, whose name its channel's managers may have changed
// since the owner last saw it. A person's own workflow is of no
// conversation either: it has none.
func notice(w Workflow, source notify.Source, cause, purpose string, line notify.Line, at time.Time) []notify.Request {
	if w.OwnerID == (uuid.UUID{}) {
		return nil
	}
	r := notify.Request{
		ID:         notify.DerivedID(w.ID, purpose+" "+at.UTC().Format(time.DateOnly), w.OwnerID),
		ChannelID:  w.ChannelID,
		Recipients: []notify.Recipient{{UserID: w.OwnerID, Source: source}},
		Subject:    notify.Subject{Kind: SubjectWorkflow, ID: w.ID},
		Line:       line,
	}
	if cause == ErrorOwnerLost {
		r.ChannelID = uuid.UUID{}
	}
	return []notify.Request{r}
}

var confirmLine = notify.Line{
	"en": "A workflow in {place} waits for you to confirm its calls",
	"de": "Ein Workflow in {place} wartet darauf, dass Sie seine Aufrufe bestätigen",
	"es": "Un flujo de trabajo en {place} espera a que usted confirme sus llamadas",
}

// ConfirmNotice asks to, who confirms w's calls, to confirm version: its
// runs in channelID wait at their first call until they do (docs/explanation/workflows.md,
// "Autonomy"). Once per version and person, however many runs wait.
func ConfirmNotice(w Workflow, to, channelID uuid.UUID, version int) []notify.Request {
	if to == (uuid.UUID{}) {
		return nil
	}
	return []notify.Request{{
		ID:         notify.DerivedID(w.ID, "workflowConfirm "+strconv.Itoa(version), to),
		ChannelID:  channelID,
		Recipients: []notify.Recipient{{UserID: to, Source: SourceWorkflowConfirm}},
		Subject:    notify.Subject{Kind: SubjectWorkflow, ID: w.ID},
		Line:       confirmLine,
	}}
}
