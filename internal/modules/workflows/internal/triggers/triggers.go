// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package triggers starts the runs of the workflows whose trigger fires:
// on a message, a member, an entry of the record, a webhook's body, a form's
// answer, a closed poll, and in a round of each api replica on a schedule's
// time, an overdue entry and a place that went quiet
// (docs/explanation/workflows.md, "Triggers"). internal/runs, which it
// builds on, runs what it starts; what a trigger does to runs is tested
// with them there.
package triggers

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
)

// Service hears what fires a trigger.
type Service struct {
	p    runs.Ports
	runs *runs.Service
}

// New returns the triggers of the workflows that r runs, on r's ports.
func New(r *runs.Service) *Service { return &Service{p: r.Ports(), runs: r} }

// MessagePosted starts the runs of the workflows whose message trigger
// listens in the channel and matches the message, and counts it for those
// whose quiet trigger does. It is the relay's, on
// chat's message.posted, and may run again: a message starts one run per
// workflow. Each workflow reads the message as its owner, so it hears
// only where the owner reads. Only a person's message fires one: a
// workflow's own posts (its service account, or a person's own workflow's
// marked as automation), an assistant's answer and an integration's
// message fire none, so no workflow loops on itself
// (docs/explanation/workflows.md, "Limits"). An end-to-end encrypted or direct conversation is
// never a place.
func (s *Service) MessagePosted(ctx context.Context, channelID, messageID uuid.UUID) error {
	ws, err := s.triggered(ctx, "message", channelID)
	if err != nil {
		return err
	}
	quiet, err := s.triggered(ctx, "quiet", channelID)
	if err != nil {
		return err
	}
	// Every workflow reads the same message: its author is asked about once.
	var authorActive *bool
	active := func(author uuid.UUID) (bool, error) {
		if authorActive == nil {
			ok, err := s.active(ctx, author)
			if err != nil {
				return false, err
			}
			authorActive = &ok
		}
		return *authorActive, nil
	}
	var errs []error
	for _, w := range append(ws, quiet...) {
		errs = append(errs, s.heardMessage(ctx, w, channelID, messageID, active))
	}
	return errors.Join(errs...)
}

func (s *Service) heardMessage(ctx context.Context, w workflows.Workflow, channelID, messageID uuid.UUID, active func(uuid.UUID) (bool, error)) error {
	owner, ok, err := s.runs.ActsIn(ctx, w, channelID)
	if err != nil || !ok {
		return err
	}
	m, err := s.p.Chat.Message(owner, messageID)
	if runs.Refused(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if m.ChannelID != channelID || m.Deleted() || m.AuthorKind != identity.KindPerson || m.Automation != nil {
		return nil
	}
	if ok, err := active(m.AuthorID); err != nil || !ok {
		return err
	}
	if trigger, ok := quietTrigger(w); ok {
		return s.countQuiet(ctx, w, trigger, channelID, m)
	}
	prog, err := engine.Parse(w.Definition)
	if err != nil {
		return nil
	}
	ok, err = s.matches(owner, prog.Trigger(), m)
	if err != nil || !ok {
		return err
	}
	_, err = s.runs.Begin(ctx, w, workflows.Started{Trigger: "message", TriggerKey: "message:" + messageID.String(), Data: map[string]string{
		"trigger.message": messageID.String(), "trigger.author": m.AuthorID.String(), "trigger.place": channelID.String(),
	}})
	return err
}

// matches reports whether a message matches a message trigger: who and
// where it is from (from), any of its words, its pattern, that it mentions
// no agent; each that is set.
func (s *Service) matches(owner context.Context, trigger map[string]any, m chat.MessageView) (bool, error) {
	if !from(trigger, m) {
		return false, nil
	}
	words, _ := trigger["words"].([]any)
	pattern, _ := trigger["pattern"].(string)
	withoutAgents, _ := trigger["withoutAgents"].(bool)
	if len(words) == 0 && pattern == "" && !withoutAgents {
		return true, nil
	}
	bodies, err := s.p.Chat.Bodies(owner, m.ChannelID, []uuid.UUID{m.ID})
	if runs.Refused(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	text := bodies[m.ID]
	if !says(text, words, pattern) {
		return false, nil
	}
	if withoutAgents {
		asks, err := s.asksAgent(owner, text)
		return err == nil && !asks, err
	}
	return true, nil
}

// says reports whether text has any of words and matches pattern, each
// where it is set.
func says(text string, words []any, pattern string) bool {
	if len(words) > 0 && !hasWord(text, words) {
		return false
	}
	if pattern == "" {
		return true
	}
	re, err := regexp.Compile(pattern)
	return err == nil && re.MatchString(text)
}

// asksAgent reports whether text mentions an agent, hosted or external,
// to which chat hands the message (chat's answers).
func (s *Service) asksAgent(ctx context.Context, text string) (bool, error) {
	people, _ := mentions.IDs(text)
	if len(people) == 0 {
		return false, nil
	}
	kinds, err := s.p.Accounts.Kinds(ctx, people)
	return slices.ContainsFunc(people, func(id uuid.UUID) bool {
		return kinds[id] == identity.KindAssistant || kinds[id] == identity.KindService
	}), err
}

// from reports whether a message matches what a message trigger says of
// it beside its text: its sender, a file, outside a thread.
func from(trigger map[string]any, m chat.MessageView) bool {
	sender, _ := trigger["senderId"].(string)
	withFile, _ := trigger["withFile"].(bool)
	outside, _ := trigger["outsideThreads"].(bool)
	return (sender == "" || sender == m.AuthorID.String()) &&
		(!withFile || len(m.Attachments) > 0) &&
		(!outside || m.ThreadRootID == (uuid.UUID{}))
}

// hasWord reports whether text holds any of words, each a word or a
// phrase ("follow-up", "status update"), regardless of case.
func hasWord(text string, words []any) bool {
	return slices.ContainsFunc(words, func(w any) bool {
		word, _ := w.(string)
		return search.HasPhrase(text, word)
	})
}

// MemberAdded starts the runs of the workflows whose member trigger
// listens in the channel, once per workflow and person who joined. Like
// MessagePosted it is the relay's, on chat's member.added.
func (s *Service) MemberAdded(ctx context.Context, channelID, userID uuid.UUID) error {
	if userID == (uuid.UUID{}) {
		return nil
	}
	ws, err := s.triggered(ctx, "member", channelID)
	if err != nil || len(ws) == 0 {
		return err
	}
	kinds, err := s.p.Accounts.Kinds(ctx, []uuid.UUID{userID})
	if err != nil || kinds[userID] != identity.KindPerson {
		return err
	}
	if active, err := s.active(ctx, userID); err != nil || !active {
		return err
	}
	var errs []error
	for _, w := range ws {
		_, ok, err := s.runs.ActsIn(ctx, w, channelID)
		if err != nil || !ok {
			errs = append(errs, err)
			continue
		}
		_, err = s.runs.Begin(ctx, w, workflows.Started{Trigger: "member", TriggerKey: "member:" + userID.String(), Data: map[string]string{
			"trigger.member": userID.String(), "trigger.place": channelID.String(),
		}})
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// triggered are the workflows whose trigger of kind listens in channelID:
// the channels' own, and the workspace workflows its labels bring, each
// as it runs there.
func (s *Service) triggered(ctx context.Context, kind string, channelID uuid.UUID) ([]workflows.Workflow, error) {
	ws, err := s.p.Store.Triggered(ctx, kind, channelID)
	if err != nil {
		return nil, err
	}
	brought, err := s.labeled(ctx, kind, channelID)
	return append(ws, brought...), err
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

// active reports whether a person's account is enabled. An event the
// relay delivers late may name a person disabled or erased meanwhile: it
// starts no run, so no run keeps the id erasure took off the others.
func (s *Service) active(ctx context.Context, person uuid.UUID) (bool, error) {
	ids, err := s.p.Accounts.ActiveOf(ctx, []uuid.UUID{person})
	return slices.Contains(ids, person), err
}
