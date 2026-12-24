// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"errors"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
)

// assistantDeadline is how long an agent step waits for its answer
// to close; chat closes an answer whose run stalls well before.
const assistantDeadline = time.Hour

// AnswerChanged wakes the run whose agent step waits on the answer
// messageID, once the answer closed (chat's answer.updated, which also
// comes each time a streaming answer grows, so only a close wakes). An
// answer the owner can no longer read wakes the run too: its step finds
// out why.
func (s *Service) AnswerChanged(ctx context.Context, messageID uuid.UUID) error {
	r, err := s.p.Store.RunAtStep(ctx, messageID)
	if errors.Is(err, workflows.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	w, err := s.workflowOf(ctx, r)
	if errors.Is(err, workflows.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	owner, ok, err := s.ActsIn(ctx, w, r.ChannelID)
	if err != nil {
		return err
	}
	if ok {
		m, err := s.p.Chat.Message(owner, messageID)
		if err != nil && !Refused(err) {
			return err
		}
		if err == nil && m.Answer.Open() && !m.Deleted() {
			return nil
		}
	}
	_, err = s.p.Store.WakeStep(ctx, messageID, s.p.Now())
	return err
}

// assistant runs the step's assistant in its place for the workflow's
// owner, through the assistants' own path (chat's wake): their budget,
// limits, audit and rules hold as for any answer. The run's channel, the
// workflow's, pays and counts it in its event rules' runs of the hour,
// wherever the step answers, and the owner's own hour counts it too. The
// owner must be able to post in the place, and the assistant must answer
// there: a member, with the channel's assistants on; nothing is asked
// otherwise. Only the step's instruction instructs; what its references
// name goes along as material, a message by its id, whose text the run
// reads when it starts (docs/explanation/workflows.md, "Data between steps"). The answer's id
// is the step's effect id, so a job that runs twice asks once, and the
// step waits until the answer closed: with an answer it gives the
// message, whose text a later step reads through chat.
// A step that fails after it asked cancels its answer: nothing waits for
// it any more.
func (s *Service) assistant(ctx context.Context, a act) (outcome, error) {
	run := s.askAgent
	if a.w.BuiltIn == workflows.BuiltInUpkeep {
		run = s.keepUp
	}
	out, err := run(ctx, a)
	if err != nil || out.failed == "" {
		return out, err
	}
	if err := s.cancelAsked(ctx, a.w, a.r.ID, a.claim); err != nil {
		return outcome{}, err
	}
	return out, nil
}

// askAgent asks the step's assistant once, and on each wake reads its
// answer: closed, the answer says how the step ended; open, the owner and
// the assistant must still be able to act there.
func (s *Service) askAgent(ctx context.Context, a act) (outcome, error) {
	place, msg, failed, err := s.askPlace(ctx, a)
	if err != nil || failed != nil {
		return deref(failed), err
	}
	assistantID, err := targetOf(a, "agentId")
	if err != nil {
		return outcome{failed: workflows.ErrorStepFailed}, nil //nolint:nilerr // an assistant the run does not hold fails the step
	}
	// Woken, the step finds its answer: a closed one says how the step
	// ended, whatever the assistant may do now.
	m, err := s.p.Chat.Message(a.owner, a.claim.EffectID)
	if err != nil && !Refused(err) {
		return outcome{}, err
	}
	asked := err == nil
	if asked && (!m.Answer.Open() || m.Deleted()) {
		return s.answered(ctx, a, place, msg.ThreadRootID, assistantID)
	}
	if failed, err := s.answersThere(ctx, assistantID, place); err != nil || failed != nil {
		return deref(failed), err
	}
	if asked {
		return s.answered(ctx, a, place, msg.ThreadRootID, assistantID)
	}
	if failed, err := s.wakeAssistant(ctx, a, assistantID, place, msg.ThreadRootID); err != nil || failed != nil {
		return deref(failed), err
	}
	return s.answered(ctx, a, place, msg.ThreadRootID, assistantID)
}

// askPlace is the step's place and a message there, once the owner may
// post in it (ownerPosts); a place they lost the workflow's account
// leaves.
func (s *Service) askPlace(ctx context.Context, a act) (uuid.UUID, chat.NewMessage, *outcome, error) {
	place, msg, failed, err := s.ownerPosts(a, func() (string, error) { return "?", nil })
	if failed != nil && failed.failed == workflows.ErrorPlaceLost {
		s.leave(ctx, a.w.AccountID, place)
	}
	return place, msg, failed, err
}

// wakeAssistant asks the assistant through chat's wake, once: the
// answer's id is the step's effect id. Failed when chat refuses it.
func (s *Service) wakeAssistant(ctx context.Context, a act, assistantID, place, root uuid.UUID) (*outcome, error) {
	instruction, _ := a.step.Fields["instruction"].(string)
	material, messages, err := s.material(a, instruction)
	if err != nil {
		return nil, err
	}
	req := wake.Request{
		ReplyID: a.claim.EffectID, AssistantID: assistantID, For: actorID(a.w), ChannelID: place, ThreadRootID: root,
		Asked: chat.AskedByWorkflow,
		Wake: wakes.Wake{
			Kind: wakes.WakeWorkflow, ItemID: a.r.ID, Instruction: instruction, Material: material, Messages: messages,
			BilledChannelID: a.r.ChannelID,
			WorkflowID:      a.w.ID, RunDepth: a.r.Depth,
		},
	}
	if a.w.Personal() {
		// A person's own workflow has no channel: its person's personal side
		// pays, within their own runs of the hour (docs/explanation/workflows.md, "Billing").
		req.Wake.Personal = true
		// The channel it reads beside its place, as the person may read it
		// when the answer runs (the assistant's reading checks it then).
		if reads, err := targetOf(a, "reads"); err == nil {
			req.Wake.ScopeID = reads
		}
	}
	if a.w.Workspace() {
		// A workspace workflow's run is for its own account, no person:
		// only the channel's limits count (docs/explanation/workflows.md, "Billing"). Chat
		// opens the answer as the run's principal, held to the run's
		// channel; the answer's run rebuilds the account held to the
		// channel that pays, the same one (assistant's runs.AskerOf).
		req.Wake.Unowned = true
		if p, err := identity.PrincipalFrom(a.owner); err == nil {
			req.Person = p
		}
	}
	err = s.p.Chat.WakeAssistant(ctx, req)
	if Refused(err) || errors.Is(err, chat.ErrIDTaken) {
		return &outcome{failed: workflows.ErrorStepFailed}, nil
	}
	return nil, err
}

// answersThere is nil when the assistant answers in place, read as the
// assistant as identity rebuilds it now, as an event rule's is: an active
// account, a member of the place, not archived, with the channel's
// assistants on. Failed as agentLost, which pauses the workflow,
// when it does not.
func (s *Service) answersThere(ctx context.Context, assistantID, place uuid.UUID) (*outcome, error) {
	lost := &outcome{failed: workflows.ErrorAgentLost, lost: true}
	p, err := s.p.Accounts.PrincipalOf(ctx, assistantID, uuid.UUID{})
	if Refused(err) {
		return lost, nil
	}
	if err != nil {
		return nil, err
	}
	c, err := s.p.Chat.Channel(identity.WithPrincipal(ctx, p), place)
	if err != nil && !Refused(err) {
		return nil, err
	}
	if err != nil || c.Role == "" || c.Archived() || c.AssistantMode == chat.AssistantOff {
		return lost, nil
	}
	return nil, nil
}

// answered is how the step stands with its answer. Open, it waits until
// the step's deadline; past it the step fails as timedOut, which cancels
// the answer (assistant), so it does not run later. Closed by a spending
// limit or billing, or because the assistant may not answer there (any more),
// the workflow pauses as the ADR says, whatever the step's onFailure;
// at the hour's runs, with another problem, or deleted, the step failed.
// With an answer it gives the message, which starts the run's thread there
// when the step has none.
func (s *Service) answered(ctx context.Context, a act, place, root, assistantID uuid.UUID) (outcome, error) {
	reply := a.claim.EffectID
	m, err := s.p.Chat.Message(a.owner, reply)
	if Refused(err) {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	if err != nil {
		return outcome{}, err
	}
	if m.Answer.Open() && !m.Deleted() {
		if deadline := a.claim.StartedAt.Add(assistantDeadline); a.now.Before(deadline) {
			return outcome{waitUntil: deadline, values: map[string]string{}}, nil
		}
		return outcome{failed: workflows.ErrorTimedOut}, nil
	}
	if m.Deleted() {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	if failed := unanswered(m.Answer.Problem); failed != nil {
		return *failed, nil
	}
	values := map[string]string{"steps." + a.step.ID + ".message": reply.String()}
	if root == (uuid.UUID{}) && threadMode(a.step) == "run" {
		values[runThread(place)] = reply.String()
	}
	return outcome{values: values, acted: acted(a, place, map[string]string{"messageId": reply.String(), "agentId": assistantID.String()})}, nil
}

// unanswered is how an answer's or an upkeep's problem p fails its step;
// nil for none.
func unanswered(p chat.AnswerProblem) *outcome {
	switch {
	case p == chat.ProblemRateLimited:
		// The hour's runs come back by themselves: the run fails, and
		// the workflow stays on.
		return &outcome{failed: workflows.ErrorAgentLimit}
	case refusedToPay(p):
		return &outcome{failed: workflows.ErrorAgentLimit, lost: true}
	case p == chat.ProblemNoAccess || p == chat.ProblemDisabled:
		return &outcome{failed: workflows.ErrorAgentLost, lost: true}
	case p != "":
		return &outcome{failed: workflows.ErrorStepFailed}
	}
	return nil
}

// refusedToPay reports whether a spending limit or billing refused an
// answer, which lasts until somebody changes it: the workflow pauses and
// says why (docs/explanation/workflows.md, "Billing").
func refusedToPay(p chat.AnswerProblem) bool {
	switch p {
	case chat.ProblemOrganizationLimit, chat.ProblemChannelLimit, chat.ProblemPersonalLimit,
		chat.ProblemPersonLimit, chat.ProblemNoOrganizationKey, chat.ProblemNoChannelKey, chat.ProblemNoPersonalKey,
		chat.ProblemWrongProvider, chat.ProblemUnpriced, chat.ProblemKeyRejected:
		return true
	}
	return false
}

// material is what the instruction's references name, by name: the
// values the run holds and each message whose text a reference names
// ({{trigger.text}}) by its id, never its text, which the assistant's run
// reads as the owner when it starts. A document's title is a value, read now.
// A reference without a value, and an entry's text, are left out.
func (s *Service) material(a act, instruction string) (map[string]string, map[string]uuid.UUID, error) {
	types := definition.TypesOf(a.prog.TriggerKind(), a.prog.StepKinds())
	values, messages := map[string]string{}, map[string]uuid.UUID{}
	_, err := engine.Fill(instruction, func(ref string) (string, bool, error) {
		if v, ok := a.r.Data[ref]; ok {
			values[ref] = v
			return v, true, nil
		}
		prefix, ok := definition.TextOf(types, ref)
		if !ok {
			return "", false, nil
		}
		// An entry's text goes to no job: the wake's job carries no text
		// (chat's wakes), and an entry is no message its run could read.
		// The assistant gets the entry's id ({{trigger.entry}}) and reads
		// the channel's record itself.
		if _, named := a.r.Data[prefix+".entry"]; named {
			return "", false, nil
		}
		// Its message keeps the title the document was created with, so the
		// job carries the title itself.
		if title, named, err := s.documentTitle(a, prefix); named {
			if title != "" {
				values[ref] = title
			}
			return title, title != "", err
		}
		if id, err := uuid.Parse(a.r.Data[prefix+".message"]); err == nil {
			messages[ref] = id
		}
		return "", false, nil
	})
	return values, messages, err
}

// upkeepWait is how long an upkeep's step waits before it looks again
// whether its run ended, which posts nothing that could wake it.
const upkeepWait = time.Minute

// keepUp runs the channel's upkeep in place of an answer
// (docs/explanation/documents-and-polls.md, "Upkeep"): the assistant reads
// what came since the workflow's last run that succeeded, once by the
// step's effect id, for the workflow's owner, and the channel side pays.
// Its problems end the step as an answer's do.
func (s *Service) keepUp(ctx context.Context, a act) (outcome, error) {
	place := a.r.ChannelID
	agent, err := targetOf(a, "agentId")
	if err != nil || s.p.Upkeep == nil {
		return outcome{failed: workflows.ErrorStepFailed}, nil //nolint:nilerr // without its assistant the step fails
	}
	if failed, err := s.answersThere(ctx, agent, place); err != nil || failed != nil {
		return deref(failed), err
	}
	u := module.UpkeepRun{
		ID: a.claim.EffectID, AssistantID: agent, ChannelID: place, For: actorID(a.w),
		WorkflowID: a.w.ID, WorkflowRunID: a.r.ID, RunDepth: a.r.Depth,
	}
	u.Document = func(ctx context.Context) (uuid.UUID, error) { return s.keptDocument(ctx, u.ID, agent, place) }
	before, err := s.p.Store.Runs(ctx, a.w.ID, place, a.r.ID, maxPerRound)
	if err != nil {
		return outcome{}, err
	}
	if i := slices.IndexFunc(before, func(r workflows.Run) bool { return r.State == workflows.RunSucceeded }); i >= 0 {
		u.Since = before[i].CreatedAt
	}
	state, err := s.p.Upkeep.KeepUp(ctx, u)
	if err != nil {
		return outcome{}, err
	}
	if state.Open() {
		if a.now.Before(a.claim.StartedAt.Add(assistantDeadline)) {
			return outcome{waitUntil: a.now.Add(upkeepWait), values: map[string]string{}}, nil
		}
		return outcome{failed: workflows.ErrorTimedOut}, nil
	}
	if failed := unanswered(state.Problem); failed != nil {
		return *failed, nil
	}
	return outcome{acted: acted(a, place, map[string]string{"agentId": agent.String()})}, nil
}

// keptDocument is the channel document the assistant keeps, created as the
// assistant when the channel has none; zero where it may not, as where the
// channel lets automation only propose: a new document is no proposal.
func (s *Service) keptDocument(ctx context.Context, run, agent, place uuid.UUID) (uuid.UUID, error) {
	if s.p.Documents == nil {
		return uuid.UUID{}, nil
	}
	p, err := s.p.Accounts.PrincipalOf(ctx, agent, uuid.UUID{})
	if err != nil {
		return uuid.UUID{}, err
	}
	p.Channels = []uuid.UUID{place}
	ctx = identity.WithPrincipal(ctx, p)
	autonomy, err := s.p.Chat.Autonomy(ctx, place)
	if err != nil {
		return uuid.UUID{}, err
	}
	var d documents.Document
	if autonomy == identity.AutonomyAct {
		d, err = s.p.Documents.OpenChannelDocumentIn(ctx, place, documents.Run{ID: run})
	} else {
		d, err = s.p.Documents.ChannelDocument(ctx, place)
	}
	if documentRefused(err) {
		return uuid.UUID{}, nil
	}
	return d.ID, err
}
