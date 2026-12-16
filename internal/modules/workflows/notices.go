// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
)

// The notices a workflow's owner gets (ADR 0037, "Audit and
// observability"): a paused workflow and a failed run, once per cause and
// day. They go with the change that causes them, in its transaction.
const (
	// SourceWorkflowPaused tells the owner that the engine paused their
	// workflow, until someone enables it again.
	SourceWorkflowPaused notify.Source = "workflowPaused"
	// SourceWorkflowRunFailed tells the owner that a run of their workflow
	// failed.
	SourceWorkflowRunFailed notify.Source = "workflowRunFailed"
	// SubjectWorkflow is the subject kind of both: the workflow.
	SubjectWorkflow = "workflow"
	// PauseFailures is why a workflow paused after FailuresBeforePause
	// failed runs in a row; the others are the error codes ownerLost,
	// placeLost and accountLost.
	PauseFailures = "failures"
)

// pausedLines are the push texts of a pause by its reason.
var pausedLines = map[string]notify.Line{
	PauseFailures: {"en": "A workflow paused in {place} after 5 failed runs in a row",
		"de": "Ein Workflow wurde in {place} nach 5 fehlgeschlagenen Läufen in Folge pausiert",
		"es": "Un flujo de trabajo se pausó en {place} tras 5 ejecuciones fallidas seguidas"},
	ErrorOwnerLost: {"en": "A workflow paused in {place}: its owner lost access",
		"de": "Ein Workflow wurde in {place} pausiert: Die Person, der er gehört, hat keinen Zugang mehr",
		"es": "Un flujo de trabajo se pausó en {place}: su propietario perdió el acceso"},
	ErrorPlaceLost: {"en": "A workflow paused in {place}: its owner no longer reaches a place it posts to",
		"de": "Ein Workflow wurde in {place} pausiert: Die Person, der er gehört, erreicht einen Ort nicht mehr, an den er schreibt",
		"es": "Un flujo de trabajo se pausó en {place}: su propietario ya no llega a un lugar donde publica"},
	ErrorAccountLost: {"en": "A workflow paused in {place}: an admin disabled its account",
		"de": "Ein Workflow wurde in {place} pausiert: Ein Admin hat sein Konto deaktiviert",
		"es": "Un flujo de trabajo se pausó en {place}: un administrador desactivó su cuenta"},
}

var failedLine = notify.Line{
	"en": "A workflow run failed in {place}",
	"de": "Ein Workflow-Lauf ist in {place} fehlgeschlagen",
	"es": "Una ejecución de un flujo de trabajo falló en {place}",
}

// PausedNotice tells w's owner that the engine paused w for reason at;
// none when w has no owner. The same workflow, reason and day make the
// same request, which reaches the owner once.
func PausedNotice(w Workflow, reason string, at time.Time) []notify.Request {
	line, ok := pausedLines[reason]
	if !ok {
		line = pausedLines[PauseFailures]
	}
	return notice(w, SourceWorkflowPaused, "workflowPaused "+reason, line, at)
}

// RunFailedNotice tells w's owner that a run of w failed with code at,
// once per workflow, code and day.
func RunFailedNotice(w Workflow, code string, at time.Time) []notify.Request {
	return notice(w, SourceWorkflowRunFailed, "workflowRunFailed "+code, failedLine, at)
}

func notice(w Workflow, source notify.Source, purpose string, line notify.Line, at time.Time) []notify.Request {
	if w.OwnerID == (uuid.UUID{}) {
		return nil
	}
	return []notify.Request{{
		ID:         notify.DerivedID(w.ID, purpose+" "+at.UTC().Format(time.DateOnly), w.OwnerID),
		ChannelID:  w.ChannelID,
		Recipients: []notify.Recipient{{UserID: w.OwnerID, Source: source}},
		Subject:    notify.Subject{Kind: SubjectWorkflow, ID: w.ID},
		Line:       line,
	}}
}
