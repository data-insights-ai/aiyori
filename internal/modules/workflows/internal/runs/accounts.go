// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

// Who a workflow posts as (docs/explanation/workflows.md, "Identity"): its service account,
// made at the first post, a member of the places it posted in, retired
// with its workflow; or a person's own workflow's person.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// account is a context that acts as the workflow's service account, as
// identity authenticates it now, once it is a member of place: the owner
// adds it where it is not, which chat checks as the owner adding anyone,
// and the place is recorded so the account leaves it with the workflow.
// A disabled account fails the step as accountLost and pauses the
// workflow until an admin enables the account again; a workflow deleted
// meanwhile fails it and retires the account here, since its own
// retirement may have run before the account joined.
func (s *Service) account(ctx context.Context, a act, place uuid.UUID) (context.Context, *outcome, error) {
	as, id, out, err := s.ownAccount(ctx, a)
	if out != nil || err != nil {
		return nil, out, err
	}
	joined, err := s.p.Chat.Channel(as, place)
	if err != nil && !Refused(err) {
		return nil, nil, err
	}
	if err != nil || joined.Role == "" {
		if _, err := s.p.Chat.AddMember(a.owner, place, id); err != nil {
			if Refused(err) {
				return nil, &outcome{failed: workflows.ErrorPlaceLost, lost: true}, nil
			}
			return nil, nil, fmt.Errorf("add the workflow's account to %s: %w", place, err)
		}
	}
	err = s.p.Store.JoinPlace(ctx, a.w.ID, id, place)
	if errors.Is(err, workflows.ErrNotFound) {
		if err := s.retire(ctx, id, []uuid.UUID{place}); err != nil {
			return nil, nil, s.handOver(ctx, id, a.w.ID, err)
		}
		return nil, &outcome{failed: workflows.ErrorStepFailed}, nil
	}
	if err != nil {
		return nil, nil, err
	}
	return as, nil, nil
}

// ownAccount is a context that acts as the workflow's service account,
// made at its first use, and the account's id.
func (s *Service) ownAccount(ctx context.Context, a act) (context.Context, uuid.UUID, *outcome, error) {
	id := a.w.AccountID
	if id == (uuid.UUID{}) {
		var err error
		id, err = s.makeAccount(ctx, a)
		if errors.Is(err, workflows.ErrNotFound) {
			return nil, id, &outcome{failed: workflows.ErrorStepFailed}, nil
		}
		if err != nil {
			return nil, id, nil, err
		}
	}
	p, out, err := s.principal(ctx, id)
	if out != nil || err != nil {
		return nil, id, out, err
	}
	return identity.WithPrincipal(ctx, p), id, nil, nil
}

// tell sends the step's text to the person who started the run alone, in
// the direct conversation of the workflow's account with them; a person's
// own workflow writes there as its person, as wherever it posts. The
// conversation is no place of the workflow: it stays the person's when the
// workflow goes.
func (s *Service) tell(ctx context.Context, a act) (outcome, error) {
	person, ok, err := s.starter(ctx, a)
	if err != nil || !ok {
		return outcome{failed: workflows.ErrorStepFailed}, err
	}
	text, err := s.fill(a, "text")
	if err != nil {
		return outcome{}, err
	}
	msg := chat.NewMessage{ID: a.messageID(), Markdown: text, Run: postingRun(a)}
	as := a.owner
	if a.w.Personal() {
		msg.Automation = automationOf(a)
	} else {
		var failed *outcome
		if as, _, failed, err = s.ownAccount(ctx, a); err != nil || failed != nil {
			return deref(failed), err
		}
	}
	direct, err := s.p.Chat.OpenDirect(as, []uuid.UUID{person})
	if err == nil {
		_, err = s.p.Chat.Post(as, direct.ID, msg)
	}
	if Refused(err) {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	if err != nil {
		return outcome{}, err
	}
	return outcome{acted: acted(a, direct.ID, map[string]string{"messageId": msg.ID.String()})}, nil
}

// starter is the person who typed the run's command or answered its form,
// while they still read the run's channel, or the form's place in a
// person's own workflow, which has none. A run another workflow started, or
// an assistant's or a service account's call, has no such person.
func (s *Service) starter(ctx context.Context, a act) (uuid.UUID, bool, error) {
	id, place := a.r.StartedBy, a.r.ChannelID
	if a.prog.TriggerKind() == "form" {
		id, _ = uuid.Parse(a.r.Data["trigger.person"])
		place, _ = uuid.Parse(a.r.Data["trigger.place"])
	}
	if id == (uuid.UUID{}) {
		return id, false, nil
	}
	kinds, err := s.p.Accounts.Kinds(ctx, []uuid.UUID{id})
	if err != nil || kinds[id] != identity.KindPerson {
		return id, false, err
	}
	if place == (uuid.UUID{}) { // the person's own command, typed anywhere
		return id, id == a.w.OwnerID, nil
	}
	err = s.p.Chat.Readable(ctx, id, place)
	if Refused(err) {
		return id, false, nil
	}
	return id, err == nil, err
}

// principal is the workflow's account as identity authenticates it now.
// A disabled one fails the step as accountLost, which pauses the
// workflow until an admin enables the account again.
func (s *Service) principal(ctx context.Context, accountID uuid.UUID) (identity.Principal, *outcome, error) {
	p, err := s.p.Accounts.PrincipalOf(ctx, accountID, uuid.UUID{})
	if !Refused(err) {
		return p, nil, err
	}
	return identity.Principal{}, &outcome{failed: workflows.ErrorAccountLost, lost: true}, nil
}

// seesRun reports whether a person gets a run's data as they are now.
func (s *Service) seesRun(ctx context.Context, person, runID uuid.UUID) (bool, error) {
	p, failed, err := s.principal(ctx, person)
	if err != nil || failed != nil {
		return false, err
	}
	return s.Shows(identity.WithPrincipal(ctx, p), runID)
}

// guestsIn reports whether a guest is in the channel, where only the
// channel's own connections work.
func (s *Service) guestsIn(ctx context.Context, channelID uuid.UUID) (bool, error) {
	if channelID == (uuid.UUID{}) {
		return false, nil
	}
	members, err := s.p.Chat.MemberIDs(ctx, channelID)
	if err != nil {
		return false, err
	}
	guests, err := s.p.Accounts.Guests(ctx, members)
	return len(guests) > 0, err
}

// makeAccount makes the workflow's service account, by its owner, and
// keeps the first a workflow got when two jobs made one at once. An
// account made for a workflow deleted meanwhile goes to retirement:
// ErrNotFound.
func (s *Service) makeAccount(ctx context.Context, a act) (uuid.UUID, error) {
	made, err := s.p.Accounts.CreateWorkflowAccount(a.owner, workflows.AccountName(a.w.Name))
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("create the workflow's account: %w", err)
	}
	id, err := s.p.Store.SetAccount(ctx, a.w.ID, made.ID)
	if err != nil && !errors.Is(err, workflows.ErrNotFound) {
		// The answer may be lost after the write committed: the workflow
		// then uses this account.
		if w, rerr := s.p.Store.Workflow(ctx, a.w.ID); rerr == nil && w.AccountID == made.ID {
			return made.ID, nil
		}
	}
	if err == nil && id == made.ID {
		return id, nil
	}
	// The workflow went meanwhile, another job made one first, or whether
	// this one is stored is unknown: a write may still be queued. The
	// retirement job decides a minute later, as it disables only an
	// account the workflow does not have, and River retries it until done.
	s.retireLater(ctx, made.ID, a.w.ID)
	return id, err
}

// handOver gives an account the step could not retire to the job that
// retires it, which River retries until done, and returns why, so River
// retries the step too: a retried step whose run went with its workflow
// finds nothing left to do, the job does.
func (s *Service) handOver(ctx context.Context, accountID, workflowID uuid.UUID, cause error) error {
	s.retireLater(ctx, accountID, workflowID)
	return fmt.Errorf("retire the workflow's account %s: %w", accountID, cause)
}

// retireLater hands an account to the job that retires it. When even
// that fails, an operator has to disable it: the log names it.
func (s *Service) retireLater(ctx context.Context, accountID, workflowID uuid.UUID) {
	if err := s.p.Store.RetireAccount(ctx, accountID, workflowID); err != nil {
		s.p.Logger.LogAttrs(ctx, slog.LevelError, "workflows: an unused account is not retired; disable it",
			slog.String("account", accountID.String()), slog.Any("error", err))
	}
}

// Retire retires an account its workflow does not have (any more), for
// the job a delete or a step enqueued: it leaves every place it joined
// and is disabled. An account the workflow has stays as it is: a step
// hands over one whose storing it could not confirm. Each attempt does
// what is left, so River retries it until it is done.
func (s *Service) Retire(ctx context.Context, accountID, workflowID uuid.UUID) error {
	stored, err := s.p.Store.HasAccount(ctx, workflowID, accountID)
	if err != nil || stored {
		return err
	}
	// A workflow deleted while a hold keeps its runs ended them as
	// canceled; what their steps left open closes as its account while it
	// still may, this workflow's alone. A close that fails never keeps the
	// account enabled: it is disabled regardless, and the job retries.
	closed := s.cancelAbandoned(ctx, workflowID, s.p.Now())
	// Without its places it is disabled all the same; the retry leaves them.
	places, err := s.p.Store.AccountPlaces(ctx, accountID)
	return errors.Join(closed, err, s.retire(ctx, accountID, places))
}

// retire takes the account out of places, as integrations.DropAccount
// does for an integration's, and disables it, as itself: no person acts
// here. An account already disabled stays so.
func (s *Service) retire(ctx context.Context, accountID uuid.UUID, places []uuid.UUID) error {
	var errs []error
	for _, place := range places {
		errs = append(errs, s.drop(ctx, accountID, place))
	}
	p, err := s.p.Accounts.PrincipalOf(ctx, accountID, uuid.UUID{})
	switch {
	case Refused(err):
	case err != nil:
		errs = append(errs, err)
	default:
		if err := s.p.Accounts.DisableIntegrationAccount(identity.WithPrincipal(ctx, p), accountID); err != nil {
			errs = append(errs, fmt.Errorf("disable the workflow's account: %w", err))
		}
	}
	return errors.Join(errs...)
}

// leave takes the workflow's account out of a place its owner lost, so
// it stays in no conversation the workflow may no longer post in; a
// failure is logged, the step has failed anyway.
func (s *Service) leave(ctx context.Context, accountID, place uuid.UUID) {
	if accountID == (uuid.UUID{}) || place == (uuid.UUID{}) {
		return
	}
	if err := s.drop(ctx, accountID, place); err != nil {
		s.p.Logger.LogAttrs(ctx, slog.LevelWarn, "workflows: the account leaves a place",
			slog.String("account", accountID.String()), slog.String("place", place.String()), slog.Any("error", err))
	}
}

// LeaveIdle takes w's account out of a place whose owner is lost, once no run of the
// workflow there is open: one that waits may go on for who takes the
// workflow over, and its account closes what it left open.
func (s *Service) LeaveIdle(ctx context.Context, w workflows.Workflow, place uuid.UUID) {
	n, err := s.p.Store.OpenRunsIn(ctx, w.ID, place)
	if err != nil || n > 0 {
		return // the next run to end for want of an owner asks again
	}
	s.leave(ctx, w.AccountID, place)
}

// drop takes the account out of place and forgets it was there,
// once it closed the form it kept there.
func (s *Service) drop(ctx context.Context, accountID, place uuid.UUID) error {
	if err := s.dropFormsIn(ctx, accountID, place); err != nil {
		return err
	}
	if err := s.p.Chat.DropMember(ctx, place, accountID); err != nil && !errors.Is(err, chat.ErrNotFound) {
		return fmt.Errorf("the workflow's account leaves %s: %w", place, err)
	}
	return s.p.Store.LeavePlace(ctx, accountID, place)
}

// A person's own workflow (docs/explanation/workflows.md, "Identity"): it acts as its person,
// wherever they may act, and marks every message it posts as automation
// on their behalf ("for Ann, by workflow X"). It has no channel and no
// account of its own: its runs belong to the person.
// personActor is the person who acts for their own workflow, as they
// authenticate now: where channelID is a place (a message's, a new
// member's), once they read it and it is not end-to-end encrypted; a
// direct conversation of theirs is a place, as it is theirs.
func (s *Service) personActor(owner context.Context, channelID uuid.UUID) (context.Context, string, error) {
	if channelID == (uuid.UUID{}) {
		return owner, "", nil
	}
	c, err := s.p.Chat.Channel(owner, channelID)
	if Refused(err) || err == nil && c.Encrypted {
		return nil, workflows.ErrorPlaceLost, nil
	}
	if err != nil {
		return nil, "", err
	}
	return owner, "", nil
}

// poster is who posts a step's message in place: a person's workflow's
// person, the message marked as the workflow's (chat.Automation), which
// readers see and which starts no workflow; any other workflow's own
// account (account). Either way the message names the run, whose effect
// an answer it asks for is; a question to an agent shows the run's command.
func (s *Service) poster(ctx context.Context, a act, place uuid.UUID, msg *chat.NewMessage) (context.Context, *outcome, error) {
	msg.Run = postingRun(a)
	if a.step.Kind == "agent" {
		msg.Command = typed(a, place)
	}
	if !a.w.Personal() {
		return s.account(ctx, a, place)
	}
	msg.Automation = automationOf(a)
	return a.owner, nil, nil
}

// automationOf marks a message a person's workflow posts as theirs.
func automationOf(a act) *chat.Automation {
	return &chat.Automation{WorkflowID: a.w.ID, Name: a.w.Name, RunDepth: a.r.Depth}
}

// postingRun is a's run as what it posts names it.
func postingRun(a act) chat.WorkflowRun {
	return chat.WorkflowRun{WorkflowID: a.w.ID, ID: a.r.ID, Depth: a.r.Depth}
}

// PosterFor is who posts w's standing message msg in place, as a post step
// posts (poster), or the code of why nothing may post there; owner acts
// for w.
func (s *Service) PosterFor(ctx, owner context.Context, w workflows.Workflow, place uuid.UUID, msg *chat.NewMessage) (context.Context, string, error) {
	as, failed, err := s.poster(ctx, act{owner: owner, w: w}, place, msg)
	if err != nil || failed != nil {
		return nil, deref(failed).failed, err
	}
	return as, "", nil
}

// Reading is a context that reads and closes what accountID posted; false
// while that account is disabled.
func (s *Service) Reading(ctx context.Context, accountID uuid.UUID) (context.Context, bool, error) {
	p, failed, err := s.principal(ctx, accountID)
	if err != nil || failed != nil {
		return nil, false, err
	}
	return identity.WithPrincipal(ctx, p), true, nil
}

// PosterID is who posted a step's messages (poster), so who closes their
// buttons and polls and whom Activity names as asking: a person's
// workflow's person, any other workflow's own account. actorID differs
// for a channel's workflow, whose owner decides but whose account posts.
func PosterID(w workflows.Workflow) uuid.UUID {
	if w.Personal() {
		return w.OwnerID
	}
	return w.AccountID
}

// errNoPlace is a step without a place in a run without a channel: a
// person's workflow names every place (validateWorkflow's personPlace),
// so only a definition stored past that check has one, and the step fails.
var errNoPlace = errors.New("workflows: the step names no place, and the run has no channel")

// personOff refuses a run of a person's own workflow while the
// workspace's policy turns them off; a trigger or a schedule starts
// none then either (start, the schedule's round).
func (s *Service) personOff(ctx context.Context, w workflows.Workflow) error {
	if !w.Personal() {
		return nil
	}
	pol, err := s.p.Definitions.ForChannel(ctx, uuid.UUID{})
	if err == nil && !pol.PersonWorkflows {
		err = workflows.ErrPersonWorkflowsOff
	}
	return err
}
