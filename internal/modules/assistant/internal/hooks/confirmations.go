// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package hooks

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Confirmations lists the caller's tool calls that wait for them to
// confirm, oldest first.
func (s *Service) Confirmations(ctx context.Context) ([]runs.Confirmation, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	return s.store.PendingConfirmations(ctx, p.UserID, s.now())
}

// Pending is a call that waits for the caller to decide it; any other,
// and one that waits no more, is assistant.ErrNotFound.
func (s *Service) Pending(ctx context.Context, id uuid.UUID) (runs.Confirmation, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return runs.Confirmation{}, err
	}
	c, err := s.store.Confirmation(ctx, id)
	if err != nil {
		return runs.Confirmation{}, err
	}
	if err := s.decides(ctx, p, c); err != nil {
		return runs.Confirmation{}, err
	}
	if c.State != runs.ConfirmationPending || !s.now().Before(c.ExpiresAt) {
		return runs.Confirmation{}, assistant.ErrNotFound
	}
	return c, nil
}

// decides checks that p decides c: the person who asked, still in its
// conversation; anyone else, and a wait for a sandbox, which its run
// decides, is assistant.ErrNotFound.
func (s *Service) decides(ctx context.Context, p identity.Principal, c runs.Confirmation) error {
	if c.Job.RequestedBy != p.UserID || c.Kind == runs.ConfirmationSandbox {
		return assistant.ErrNotFound
	}
	// Someone who left the conversation, or lost it, no longer decides
	// what an assistant does there.
	if _, err := s.channels.Channel(ctx, c.Job.ChannelID); err != nil {
		if chat.Unreadable(err) {
			return assistant.ErrNotFound
		}
		return err
	}
	return nil
}

// Decide confirms or refuses a call that waits for the caller; the
// answer goes on in the work role either way. readChannel lets a
// confirmed script that asks for it (ReadsChannel) read the run's channel
// through a key made for its run; without it the script runs without a
// key, and it is refused (assistant.ErrInvalidInput) for any other call
// or with a refusal. Only the person who asked decides (someone else's
// answers assistant.ErrNotFound); one that no longer waits, or whose
// call is not the one shown (callHash, runs.ToolCall.Hash), answers
// assistant.ErrConflict: a yes approves only the call the person saw.
// An API key approves only with identity.ScopeAssistantConfirmationWrite
// (assistant.ErrForbidden); it refuses with assistant:write.
func (s *Service) Decide(ctx context.Context, id uuid.UUID, callHash string, confirm, readChannel bool, always *Always) (runs.Confirmation, error) {
	return s.decide(ctx, id, callHash, confirm, readChannel, "", always)
}

// Answer answers a question the assistant asked the caller (ask_person)
// with reply, at most assistant.MaxReply characters, and the answer goes
// on with it in the work role; Decide with confirm false declines it. Who
// may answer, and a question that no longer waits, are as for Decide; any
// other call is assistant.ErrInvalidInput.
func (s *Service) Answer(ctx context.Context, id uuid.UUID, callHash, reply string) (runs.Confirmation, error) {
	reply = strings.TrimSpace(reply)
	if reply == "" || utf8.RuneCountInString(reply) > runs.MaxReply {
		return runs.Confirmation{}, fmt.Errorf("%w: answer: 1 to %d characters", assistant.ErrInvalidInput, runs.MaxReply)
	}
	return s.decide(ctx, id, callHash, true, false, reply, nil)
}

// decide decides a confirmation for the caller: confirmed or refused,
// with whether its script may read the channel, or a question answered
// with reply.
func (s *Service) decide(
	ctx context.Context, id uuid.UUID, callHash string, confirm, readChannel bool, reply string, always *Always,
) (runs.Confirmation, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return runs.Confirmation{}, err
	}
	c, err := s.store.Confirmation(ctx, id)
	if err != nil {
		return runs.Confirmation{}, err
	}
	if err := s.decides(ctx, p, c); err != nil {
		return runs.Confirmation{}, err
	}
	if err := checkDecision(p, c, confirm, readChannel, reply, always); err != nil {
		return runs.Confirmation{}, err
	}
	rule, err := s.always(ctx, p, c, always)
	if err != nil {
		return runs.Confirmation{}, err
	}
	c.Answer = reply
	now := s.now()
	if c.State != runs.ConfirmationPending || !now.Before(c.ExpiresAt) {
		return runs.Confirmation{}, fmt.Errorf("%w: the call no longer waits", assistant.ErrConflict)
	}
	if callHash != c.Call.Hash() {
		return runs.Confirmation{}, fmt.Errorf("%w: callHash: the call is not the one shown; read it again", assistant.ErrConflict)
	}
	state := runs.ConfirmationRefused
	if confirm {
		state = runs.ConfirmationConfirmed
	}
	decided, err := s.store.Decide(ctx, c, state, readChannel, now)
	if err != nil {
		return runs.Confirmation{}, err
	}
	if !decided {
		return runs.Confirmation{}, fmt.Errorf("%w: the call no longer waits", assistant.ErrConflict)
	}
	c.State, c.DecidedAt, c.ReadGranted = state, &now, readChannel
	// The decision is recorded as soon as it holds, before the rule: the
	// call runs whether or not the rule can be stored. The rule, stored,
	// records itself (assistant.hook.created).
	s.audit.Record(ctx, audit.Entry{
		Action: audit.AssistantConfirmed, Target: "assistant-confirmations/" + c.ID.String(), Actor: p.UserID, Outcome: audit.OutcomeSuccess,
		Details: map[string]string{
			"decision": string(state), "assistant": c.Job.AssistantID.String(), "reply": c.Job.ReplyID.String(),
			"channel": c.Job.ChannelID.String(), "tool": c.Call.Name, "toolTarget": runs.AuditTarget(c.Target), "hook": c.HookID.String(),
			"readChannel": strconv.FormatBool(readChannel),
			"answered":    strconv.FormatBool(reply != ""), "always": alwaysLevel(always),
		},
	})
	if always != nil {
		// A rule that cannot be stored now is the person's to choose again
		// on the next card.
		if _, err := s.insert(ctx, p, rule); err != nil {
			return c, err
		}
	}
	return c, nil
}

// alwaysLevel is the level a decision chose, for its audit; empty for
// none.
func alwaysLevel(a *Always) string {
	if a == nil {
		return ""
	}
	return string(a.Level)
}

// checkDecision checks that a decision fits c and its caller p: a yes to a
// call from a key only with its scope, reading the channel only
// for a confirmed script that asks to, an answer for a question and a yes
// for any other call, always only with a yes.
func checkDecision(p identity.Principal, c runs.Confirmation, confirm, readChannel bool, reply string, always *Always) error {
	// Approving a call lets the assistant do it: a key approves only with
	// the scope the person grants it knowingly (docs/explanation/trust-rules.md). An answer or a
	// refusal adds nothing the assistant may do, so assistant:write does.
	if !p.Allows(identity.ScopeAssistantWrite) {
		return fmt.Errorf("%w: deciding a call with an API key needs the scope %s", assistant.ErrForbidden, identity.ScopeAssistantWrite)
	}
	if confirm && reply == "" && !p.Allows(identity.ScopeAssistantConfirmationWrite) {
		return fmt.Errorf("%w: approving a call with an API key needs the scope %s", assistant.ErrForbidden, identity.ScopeAssistantConfirmationWrite)
	}
	if readChannel && (!confirm || !c.ReadsChannel) {
		return fmt.Errorf("%w: readChannel: only to confirm a script that asks to read the channel", assistant.ErrInvalidInput)
	}
	if question := c.Call.Name == runs.AskTool; confirm && question != (reply != "") {
		return fmt.Errorf("%w: answer: a question is answered, any other call confirmed", assistant.ErrInvalidInput)
	}
	if always != nil && !confirm {
		return fmt.Errorf("%w: always: only with confirm true", assistant.ErrInvalidInput)
	}
	return nil
}

// ErrNotConfirmed: the call needs the person's yes, and there is none the
// api's own decision wrote for it, or that one was used.
var ErrNotConfirmed = errors.New("the call needs the person's confirmation")

// Spend uses a person's yes to run call in the run runID, once: for the
// api, which runs a module tool's call that needs a yes only on one its
// own decision (Decide) wrote for personID, in that run, for exactly that
// tool and input (runs.ToolCall.Hash). Anything else, and a yes used
// before, is ErrNotConfirmed: the work role, which writes the calls and
// their state, can neither make up a yes nor use one twice.
func (s *Service) Spend(ctx context.Context, id, runID, personID uuid.UUID, call runs.ToolCall) error {
	c, err := s.store.Confirmation(ctx, id)
	if errors.Is(err, assistant.ErrNotFound) {
		return ErrNotConfirmed
	}
	if err != nil {
		return err
	}
	if c.Kind != runs.ConfirmationPerson || c.State != runs.ConfirmationConfirmed || c.ConfirmedBy == (uuid.UUID{}) ||
		c.ConfirmedBy != personID || c.Job.ReplyID != runID || c.Call.Hash() != call.Hash() {
		return ErrNotConfirmed
	}
	spent, err := s.store.Spend(ctx, id, s.now())
	if err != nil {
		return err
	}
	if !spent {
		return ErrNotConfirmed
	}
	return nil
}
