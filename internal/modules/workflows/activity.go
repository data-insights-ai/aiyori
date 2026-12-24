// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"context"
	"slices"
	"strings"
	"time"
	"uuid"
)

// Quiet is what a quiet trigger counted in one place since it last fired
// there: new messages of people (docs/explanation/workflows.md,
// "Triggers").
type Quiet struct {
	WorkflowID uuid.UUID
	ChannelID  uuid.UUID
	Version    int
	// MessageIDs are the messages counted, at most MinMessages of them.
	MessageIDs []uuid.UUID
	FirstAt    time.Time
	LastID     uuid.UUID
	LastAt     time.Time
	// Quiet, MinMessages and MaxWait are the trigger's.
	Quiet       time.Duration
	MinMessages int
	MaxWait     time.Duration
}

// Due reports whether the trigger fires at now: enough messages came, and
// the place was quiet since the newest or the first waited long enough.
func (q Quiet) Due(now time.Time) bool {
	if len(q.MessageIDs) == 0 || len(q.MessageIDs) < q.MinMessages {
		return false
	}
	return !now.Before(q.LastAt.Add(q.Quiet)) || !now.Before(q.FirstAt.Add(q.MaxWait))
}

// Form is the standing form a form trigger keeps in one place: a message
// of the workflow whose answers start its runs.
type Form struct {
	WorkflowID uuid.UUID
	ChannelID  uuid.UUID
	Version    int
	// MessageID is fixed before the form is posted, so two rounds at once
	// post one.
	MessageID uuid.UUID
	// PosterID is who posted it, who alone reads its answers and closes it;
	// zero until it is posted.
	PosterID  uuid.UUID
	CreatedAt time.Time
}

// ActivityStore keeps what the triggers quiet and form hold between
// events.
type ActivityStore interface {
	// HeardQuiet counts q's one message (LastID, at LastAt) for the
	// trigger in q.ChannelID, once however often it comes. A count of an
	// older version, or one that began before since, starts anew.
	HeardQuiet(ctx context.Context, q Quiet, since time.Time) error
	// DueQuiet claims one trigger that is due (Quiet.Due), but those of the
	// workflows in skip, and inserts the runs fire gives for it, under the
	// workflow's lock and in one transaction with its count starting anew.
	// It returns the workflow, zero when none was due, and the runs added;
	// after fire's error the count stays, and the workflow names whose it
	// was. A workflow that acts no more, or at another version, fires
	// nothing.
	DueQuiet(ctx context.Context, now time.Time, skip []uuid.UUID, fire FireQuiet) (uuid.UUID, []Run, error)
	// OpenForm keeps f as the form of its workflow and place unless there
	// is one, and returns the one kept.
	OpenForm(ctx context.Context, f Form) (Form, error)
	// FormPosted records who posted the form of messageID.
	FormPosted(ctx context.Context, messageID, posterID uuid.UUID) error
	// Forms lists up to limit forms by message behind after, also of
	// workflows that are gone.
	Forms(ctx context.Context, after uuid.UUID, limit int) ([]Form, error)
	// FormOf is the form of messageID; ErrNotFound for any other message.
	FormOf(ctx context.Context, messageID uuid.UUID) (Form, error)
	DeleteForm(ctx context.Context, messageID uuid.UUID) error
}

// FireQuiet is the runs a due quiet trigger starts in its place.
type FireQuiet func(w Workflow, q Quiet) ([]Start, error)

// Reaches reports whether r is at the step at path: at the step itself,
// or in a round of it, a repeat step.
func (r Run) Reaches(path string) bool {
	return slices.ContainsFunc(r.Positions(), func(at string) bool { return at == path || strings.HasPrefix(at, path+"/do/") })
}
