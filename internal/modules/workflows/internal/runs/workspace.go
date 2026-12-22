// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

// Workspace workflows (docs/explanation/workflows.md, "A label as a place"): one definition
// runs in every channel its label is on, each run in one of them as if
// the workflow were that channel's (workflows.Workflow.InChannel): its
// limits, payer, autonomy, retention and topic. It has no owner; it acts
// as its own account, which joins a channel its label is on, so it acts
// only where a channel's owners let the workspace's workflows in.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
)

// workflowOf is the workflow of r as it runs in r's channel.
func (s *Service) workflowOf(ctx context.Context, r workflows.Run) (workflows.Workflow, error) {
	w, err := s.p.Store.Workflow(ctx, r.WorkflowID)
	return w.InChannel(r.ChannelID), err
}

// pausedHere refuses a run of a workspace workflow in a channel it paused
// in, as a conflict.
func (s *Service) pausedHere(ctx context.Context, w workflows.Workflow) error {
	if !w.Workspace() {
		return nil
	}
	paused, err := s.p.Store.PausedIn(ctx, w.ID, w.ChannelID)
	if err != nil || !paused {
		return err
	}
	return fmt.Errorf("%w: the workflow is paused in this channel", workflows.ErrConflict)
}

// labeledHere refuses, as a conflict, a workspace workflow's run in a
// channel its label is no longer on: a run there finishes, none acts
// anew, a retry neither.
func (s *Service) labeledHere(ctx context.Context, w workflows.Workflow) error {
	if !w.Workspace() {
		return nil
	}
	_, _, _, err := s.p.Definitions.AccessIn(ctx, w.ID, w.ChannelID)
	if errors.Is(err, workflows.ErrNotFound) {
		return fmt.Errorf("%w: the channel no longer has the workflow's label", workflows.ErrConflict)
	}
	return err
}

// reads reports whether the caller reads a channel, each channel asked
// once.
func (s *Service) reads(ctx context.Context, seen map[uuid.UUID]bool, channelID uuid.UUID) (bool, error) {
	if ok, known := seen[channelID]; known {
		return ok, nil
	}
	_, err := s.p.Chat.Channel(ctx, channelID)
	if err != nil && !refused(err) {
		return false, err
	}
	seen[channelID] = err == nil
	return err == nil, nil
}

// actorID is whom a workflow's effects are for and by: its owner, or a
// workspace workflow's own account.
func actorID(w workflows.Workflow) uuid.UUID {
	if w.Workspace() {
		return w.AccountID
	}
	return w.OwnerID
}

// Actor is a context that acts for w in channelID now, or the code of why
// nothing may act there: for a channel's workflow its owner, who reads
// the channel (ownerLost otherwise); for a workspace workflow its account,
// a member of the channel, which joins it while the workflow's label is
// on it (placeLost otherwise; accountLost while the account is disabled).
// A direct or encrypted conversation is never a place. A person's workflow
// acts as its person (personActor).
func (s *Service) Actor(ctx context.Context, w workflows.Workflow, channelID uuid.UUID) (context.Context, string, error) {
	if w.Workspace() {
		return s.workspaceActor(ctx, w, channelID)
	}
	owner, err := s.owner(ctx, w)
	if refused(err) {
		return nil, workflows.ErrorOwnerLost, nil // starts nothing; a step pauses the workflow
	}
	if err != nil {
		return nil, "", err
	}
	if w.Personal() {
		return s.personActor(owner, channelID)
	}
	c, err := s.p.Chat.Channel(owner, channelID)
	if refused(err) || err == nil && (c.Kind == chat.KindDirect || c.Encrypted) {
		return nil, workflows.ErrorOwnerLost, nil
	}
	if err != nil {
		return nil, "", err
	}
	return owner, "", nil
}

func (s *Service) workspaceActor(ctx context.Context, w workflows.Workflow, channelID uuid.UUID) (context.Context, string, error) {
	if w.AccountID == (uuid.UUID{}) {
		return nil, workflows.ErrorAccountLost, nil
	}
	p, err := s.p.Accounts.PrincipalOf(ctx, w.AccountID, uuid.UUID{})
	if refused(err) {
		return nil, workflows.ErrorAccountLost, nil
	}
	if err != nil {
		return nil, "", err
	}
	// The one account is a member of every labeled channel; a run acts as
	// it in its own channel alone, as a key limited to that channel would.
	p.Channels = []uuid.UUID{channelID}
	as := identity.WithPrincipal(ctx, p)
	// A command that works everywhere is in no channel by a label: the
	// caller's rights where they typed it decide (answerNow), and its
	// account joins at its first answer there.
	if on, _ := definition.EverywhereOf(w.Definition); on {
		return as, "", nil
	}
	there, lost, err := s.settled(ctx, as, w, channelID)
	if err != nil || lost != "" || there {
		return asIf(there, as), lost, err
	}
	err = s.p.Store.InPlace(ctx, w.ID, channelID, func(ctx context.Context) error {
		lost, err = s.enter(ctx, as, w, channelID)
		return err
	})
	if err != nil || lost != "" {
		return nil, lost, err
	}
	return as, "", nil
}

// settled reports whether w's account is already a member of channelID
// with the place recorded, read without the place's lock: so every
// message heard and every step there, the common case, takes no lock and
// writes nothing. lost says why the run cannot act there; neither means
// the account must enter (enter, under the lock).
func (s *Service) settled(ctx, as context.Context, w workflows.Workflow, channelID uuid.UUID) (bool, string, error) {
	c, err := s.p.Chat.Channel(as, channelID)
	switch {
	case err != nil && !refused(err):
		return false, "", err
	case err != nil || c.Role == "":
		return false, "", nil
	case c.Kind == chat.KindDirect || c.Encrypted || c.Archived():
		return false, workflows.ErrorPlaceLost, nil
	}
	places, err := s.p.Store.AccountPlaces(ctx, w.AccountID)
	return slices.Contains(places, channelID), "", err
}

// asIf is as when there, else nil: a run that cannot act has no actor.
func asIf(there bool, as context.Context) context.Context {
	if there {
		return as
	}
	return nil
}

// enter makes sure a workspace workflow's account (acting as as) is in
// channelID and that the place is recorded, under the place's lock
// (InPlace): a member is recorded again, as a leave beside an earlier
// join may have forgotten the place, so no member stays that the
// workflow never takes out. It returns why the run cannot act there.
func (s *Service) enter(ctx, as context.Context, w workflows.Workflow, channelID uuid.UUID) (string, error) {
	c, err := s.p.Chat.Channel(as, channelID)
	switch {
	case err == nil && c.Role != "":
		if c.Kind == chat.KindDirect || c.Encrypted || c.Archived() {
			return workflows.ErrorPlaceLost, nil
		}
		return s.recordPlace(ctx, w, channelID)
	case err != nil && !refused(err):
		return "", err
	}
	if s.p.Labels == nil {
		return workflows.ErrorPlaceLost, nil
	}
	on, err := s.p.Labels.PlaceLabels(ctx, channelID)
	if err != nil {
		return "", err
	}
	if !slices.Contains(on, w.LabelID) {
		return workflows.ErrorPlaceLost, nil
	}
	err = s.p.Chat.AdmitMember(as, channelID, w.AccountID)
	if refused(err) {
		return workflows.ErrorPlaceLost, nil
	}
	if err != nil {
		return "", fmt.Errorf("the workflow's account joins %s: %w", channelID, err)
	}
	return s.recordPlace(ctx, w, channelID)
}

// recordPlace records that w's account is in channelID. A workflow gone
// meanwhile may have been retired before the account joined, so the
// account leaves here.
func (s *Service) recordPlace(ctx context.Context, w workflows.Workflow, channelID uuid.UUID) (string, error) {
	err := s.p.Store.JoinPlace(ctx, w.ID, w.AccountID, channelID)
	if errors.Is(err, workflows.ErrNotFound) {
		s.leave(ctx, w.AccountID, channelID)
		return workflows.ErrorPlaceLost, nil
	}
	return "", err
}

// PlaceChanged lets the accounts of the workspace workflows that joined
// channelID leave it once it is no longer their place: their label came
// off (chat's channel_labels.changed), or the channel was archived
// (channel.updated), which no label brings a workflow to (docs/explanation/workflows.md,
// "Identity"). An account with a run still open there stays until that
// run ends (ended).
func (s *Service) PlaceChanged(ctx context.Context, channelID uuid.UUID) error {
	ws, err := s.p.Store.JoinedIn(ctx, channelID)
	if err != nil {
		return err
	}
	for _, w := range ws {
		if err := s.leaveUnlabeled(ctx, w, channelID); err != nil {
			return err
		}
	}
	return nil
}

// ended lets a workspace workflow's account leave the channel of a run
// that ended when the label is no longer on it and no other run is open
// there: the run that ended was the last one the label let in. A failure
// is logged; the run's end stands, and the next label change or run end
// tries again.
func (s *Service) ended(ctx context.Context, r workflows.Run) {
	w, err := s.p.Store.Workflow(ctx, r.WorkflowID)
	if err == nil && w.Workspace() {
		err = s.leaveUnlabeled(ctx, w, r.ChannelID)
	}
	if err != nil && !errors.Is(err, workflows.ErrNotFound) {
		s.p.Logger.LogAttrs(ctx, slog.LevelWarn, "workflows: the account leaves a channel without the label",
			slog.String("run", r.ID.String()), slog.Any("error", err))
	}
}

// leaveUnlabeled takes w's account out of channelID unless w's label is
// on it or a run of w is still open there. Each caller counts after its
// own run's end committed, so of two runs that end at once the later
// count sees neither open. It holds the place's lock (InPlace), as a run
// entering does: a run that enters meanwhile either came first, and is
// counted, or waits and joins again after the leave.
func (s *Service) leaveUnlabeled(ctx context.Context, w workflows.Workflow, channelID uuid.UUID) error {
	if s.p.Labels == nil {
		return nil
	}
	// A channel that keeps the label, as at most runs' end, needs no lock;
	// under it the label is read again.
	if on, err := s.p.Labels.PlaceLabels(ctx, channelID); err != nil || slices.Contains(on, w.LabelID) {
		return err
	}
	return s.p.Store.InPlace(ctx, w.ID, channelID, func(ctx context.Context) error {
		on, err := s.p.Labels.PlaceLabels(ctx, channelID)
		if err != nil || slices.Contains(on, w.LabelID) {
			return err
		}
		open, err := s.p.Store.OpenRunsIn(ctx, w.ID, channelID)
		if err != nil || open > 0 {
			return err
		}
		return s.drop(ctx, w.AccountID, channelID)
	})
}

// labeled are the workspace workflows whose trigger is of kind and
// whose label is on channelID, as they run there; none while they are
// disabled or paused there, and none in a channel that is no place.
func (s *Service) labeled(ctx context.Context, kind string, channelID uuid.UUID) ([]workflows.Workflow, error) {
	if s.p.Labels == nil {
		return nil, nil
	}
	on, err := s.p.Labels.PlaceLabels(ctx, channelID)
	if err != nil || len(on) == 0 {
		return nil, err
	}
	ws, err := s.p.Store.Labeled(ctx, on, channelID)
	if err != nil {
		return nil, err
	}
	out := ws[:0]
	for _, w := range ws {
		prog, err := engine.Parse(w.Definition)
		if err == nil && w.Acts() && prog.TriggerKind() == kind {
			out = append(out, w.InChannel(channelID))
		}
	}
	return out, nil
}

// fireWorkspace is the run a workspace workflow's schedule starts in each
// channel its label is on and where it did not pause, each within that
// channel's limits: one run per channel, each its own job on the queue.
func (s *Service) fireWorkspace(ctx context.Context, w workflows.Workflow, st workflows.Started) ([]workflows.Start, error) {
	if s.p.Labels == nil {
		return nil, nil
	}
	places, err := s.p.Labels.Places(ctx, w.LabelID)
	if err != nil {
		return nil, err
	}
	var out []workflows.Start
	for _, channelID := range places {
		in := w.InChannel(channelID)
		if paused, err := s.p.Store.PausedIn(ctx, w.ID, channelID); err != nil || paused {
			if err != nil {
				return nil, err
			}
			continue
		}
		pol, err := s.policyIn(ctx, in, channelID)
		if err != nil {
			return nil, err
		}
		out = append(out, workflows.Start{Run: s.newRun(in, st), Limits: pol.Limits.Runs()})
	}
	return out, nil
}
