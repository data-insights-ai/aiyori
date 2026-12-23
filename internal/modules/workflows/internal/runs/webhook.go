// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
)

// WebhookReceived starts the runs of the workflow whose webhook trigger
// took the body receivedID (integrations' webhook.received): one in a
// channel's workflow's channel, once its owner may act there, one in each
// channel a workspace workflow's label is on. The body's fields are
// values of the run as text (trigger.body.<field>) and never name a
// target (docs/explanation/workflows.md, "Data fills text, never targets"). It may run again:
// a body starts one run per channel, and is forgotten once they started.
func (s *Service) WebhookReceived(ctx context.Context, workflowID, receivedID uuid.UUID) error {
	body, err := s.p.Calls.ReceivedBody(ctx, receivedID)
	if errors.Is(err, integrations.ErrNotFound) {
		return nil // forgotten after its runs started
	}
	if err != nil {
		return err
	}
	if body.WorkflowID == workflowID {
		if err := s.startFromWebhook(ctx, workflowID, receivedID, body.Body); err != nil {
			return err
		}
	}
	return s.p.Calls.ForgetReceived(ctx, receivedID)
}

func (s *Service) startFromWebhook(ctx context.Context, workflowID, receivedID uuid.UUID, body []byte) error {
	w, err := s.p.Store.Workflow(ctx, workflowID)
	if errors.Is(err, workflows.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	prog, err := engine.Parse(w.Definition)
	if err != nil || !w.Acts() || prog.TriggerKind() != "webhook" {
		return nil //nolint:nilerr // a disabled workflow, or one whose trigger changed, takes the body and starts nothing
	}
	st := workflows.Started{Trigger: "webhook", TriggerKey: "webhook:" + receivedID.String(), Data: definition.OpenValues("trigger.body", body)}
	if w.Personal() {
		// No channel: its person's run, each step checking its place.
		_, err := s.start(ctx, w, st)
		return err
	}
	if !w.Workspace() {
		if _, ok, err := s.placeOfOwner(ctx, w, w.ChannelID); err != nil || !ok {
			return err
		}
		_, err := s.start(ctx, w, st)
		return err
	}
	if s.p.Labels == nil {
		return nil
	}
	places, err := s.p.Labels.Places(ctx, w.LabelID)
	if err != nil {
		return err
	}
	var errs []error
	for _, channelID := range places {
		paused, err := s.p.Store.PausedIn(ctx, w.ID, channelID)
		if err == nil && !paused {
			_, err = s.start(ctx, w.InChannel(channelID), st)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// A post step posts its text, or the message a webhook trigger's body
// describes in today's incoming webhook payload; the answers to that
// message's buttons and form go to the step's action URL, sent as a call
// sends (docs/explanation/workflows.md, "Steps").

// postContent is what a post step posts: its text, or the webhook's
// message with its cards, buttons and form. The body is data, so its
// text has its mentions escaped and nothing in it names a target; false
// when it is no such message.
func (s *Service) postContent(a act) (func() (string, error), func(*chat.NewMessage), bool) {
	if a.step.Fields["message"] != "webhook" {
		return func() (string, error) { return s.fill(a, "text") }, nil, true
	}
	m, err := integrations.ParseWebhookMessage([]byte(a.r.Data["trigger.body"]))
	if err != nil {
		return nil, nil, false
	}
	text := mentions.Escape(m.Markdown)
	if a.r.Data[leadMentions] == "kept" {
		text = m.Markdown // a copied webhook's, checked as it was (integrations.MayNotify)
	}
	// A name the body may not show under leaves the message under the
	// account's, as the post runs after the request was answered. Only a
	// channel's workflow, which posts as its own account, takes one
	// (definition.Field.Only).
	allowed, _ := a.prog.Trigger()["overrides"].(bool)
	allowed = allowed && a.w.Scope == workflows.ScopeChannel
	persona, _ := integrations.PersonaOf(allowed, m.Persona)
	return func() (string, error) { return text, nil }, func(msg *chat.NewMessage) {
		msg.Cards, msg.Interaction, msg.Persona = m.Cards, m.Interaction, persona
		withLead(a, msg)
	}, true
}

// An incoming webhook the upgrade copied answers its old URL as it did
// before (docs/explanation/workflows.md, "Integrations, event rules and recurring tasks become
// workflows": nothing outside notices): its workflow's leading post of
// the webhook's message runs in the request, with what the old URL takes
// beside the message, and the request answers with that message. The run
// goes on with its other steps as any run.

// The run's data of what the old URL took beside the message. A
// definition cannot name them (its references are trigger.* and steps.*),
// so only the request sets them, from what integrations checked.
const (
	leadThread   = "webhook.threadRootId"
	leadFiles    = "webhook.files"
	leadName     = "webhook.username"
	leadEmoji    = "webhook.icon_emoji"
	leadMentions = "webhook.mentions"
)

// errNoLeadPost refuses a post the workflow's owner may not make there:
// the request gets the refusal, and no run starts.
var errNoLeadPost = fmt.Errorf("%w: the webhook's workflow may not post this there", integrations.ErrForbidden)

type postedKey struct{}

// noted is where the request's leading post notes its message; once is
// the request's Idempotency-Key (chat.NewMessage.Once).
type noted struct {
	m    chat.MessageView
	once chat.Once
}

// leadPath is the leading post's: a run a retry moves may be past it.
const leadPath = "/steps/0"

// onceOf is the key of the request that moves its run itself, for its
// leading post alone.
func onceOf(ctx context.Context, path string) chat.Once {
	if n, ok := ctx.Value(postedKey{}).(*noted); ok && path == leadPath {
		return n.once
	}
	return nil
}

// notePosted notes the leading post's message for the request that moves
// its run itself (PostCopied).
func notePosted(ctx context.Context, path string, m chat.MessageView) {
	if n, ok := ctx.Value(postedKey{}).(*noted); ok && path == leadPath {
		n.m = m
	}
}

// PostCopied implements integrations.WorkflowPosts: the copied webhook's
// workflow (of its id) posts the webhook's message in the request. What
// the request names is checked before a run starts, so a refused request
// fails no run: the owner's post there with its thread, and the files,
// fetched and uploaded as the workflow's account. The run is held, so
// this request moves its first step; that move queues the rest. A request
// lost after its run was stored leaves the run to its retry (keyedRun).
func (s *Service) PostCopied(ctx context.Context, workflowID uuid.UUID, body []byte, with integrations.CopiedPost) (chat.MessageView, error) {
	w, prog, err := s.copiedHook(ctx, workflowID)
	if err != nil {
		return chat.MessageView{}, err
	}
	owner, lost, err := s.Actor(ctx, w, w.ChannelID)
	if err != nil {
		return chat.MessageView{}, err
	}
	if lost != "" {
		return chat.MessageView{}, fmt.Errorf("%w: the webhook's workflow cannot act for its owner", integrations.ErrConflict)
	}
	data := definition.OpenValues("trigger.body", body)
	leadData(data, with)
	first, err := prog.Step(leadPath)
	if err != nil {
		return chat.MessageView{}, err
	}
	a := act{owner: owner, w: w, r: workflows.Run{ChannelID: w.ChannelID, Data: data}, prog: prog, step: first}
	if with.Once != nil && with.Once.Posted() != (uuid.UUID{}) {
		return s.postedLead(ctx, a, with.Once)
	}
	r, trigger, err := s.keyedRun(ctx, w.ID, with.Once)
	if errors.Is(err, workflows.ErrNotFound) {
		if err := s.leadChecks(ctx, a, with.Attach); err != nil {
			return chat.MessageView{}, err
		}
		r, err = s.startHeld(ctx, w, workflows.Started{Trigger: "webhook", TriggerKey: trigger, Data: data})
	}
	if err != nil {
		return chat.MessageView{}, err
	}
	if r.State == workflows.RunSkipped {
		return chat.MessageView{}, integrations.ErrRateLimited
	}
	return s.leadOf(ctx, a, r, with.Once)
}

// keyKept is how long an Idempotency-Key answers its retries (IdempotencyKey
// in api/core.yaml).
const keyKept = 24 * time.Hour

// keyedRun is the run an earlier request with the key started within
// keyKept, else ErrNotFound with the trigger key of a new one. The trigger
// key names the day it started, so the key starts another run later.
func (s *Service) keyedRun(ctx context.Context, workflowID uuid.UUID, key chat.Once) (workflows.Run, string, error) {
	if key == nil || key.Key() == "" {
		return workflows.Run{}, "webhook:" + uuid.NewV7().String(), workflows.ErrNotFound
	}
	now, sum := s.p.Now(), sha256.Sum256([]byte(key.Key()))
	on := func(day time.Time) string {
		return "webhook:" + day.UTC().Format(time.DateOnly) + ":" + hex.EncodeToString(sum[:])
	}
	for _, day := range []time.Time{now, now.Add(-keyKept)} {
		r, err := s.p.Store.RunByTrigger(ctx, workflowID, on(day))
		if err == nil && now.Sub(r.CreatedAt) < keyKept {
			return r, r.TriggerKey, nil
		}
		if err != nil && !errors.Is(err, workflows.ErrNotFound) {
			return workflows.Run{}, "", err
		}
	}
	return workflows.Run{}, on(now), workflows.ErrNotFound
}

// leadOf is the message of r's leading post, which this request makes
// unless the run is past it: its job posts it, without the request's key,
// once the request was lost.
func (s *Service) leadOf(ctx context.Context, a act, r workflows.Run, key chat.Once) (chat.MessageView, error) {
	if body, ok := r.Data["trigger.body"]; ok && body != a.r.Data["trigger.body"] {
		return chat.MessageView{}, integrations.ErrKeyReused
	}
	if r.At(leadPath) {
		n := &noted{once: key}
		if err := s.Advance(context.WithValue(ctx, postedKey{}, n), r.ID); err != nil || n.m.ID != (uuid.UUID{}) {
			return n.m, err
		}
	}
	steps, err := s.p.Store.RunSteps(ctx, r.ID)
	if err != nil {
		return chat.MessageView{}, err
	}
	i := slices.IndexFunc(steps, func(st workflows.StepRun) bool { return st.Path == leadPath && st.State == workflows.StepSucceeded })
	if i < 0 {
		return chat.MessageView{}, fmt.Errorf("%w: the webhook's workflow did not post; its run tells why", integrations.ErrConflict)
	}
	id := steps[i].EffectID
	m, err := s.postedLead(ctx, a, postedAs(id))
	if errors.Is(err, chat.ErrNotFound) {
		m.ID, m.DeletedAt, err = id, new(s.p.Now()), nil // removed since
	}
	return m, err
}

// postedAs is a message a run posted, as the key that posted it.
type postedAs uuid.UUID

func (postedAs) Key() string                           { return "" }
func (id postedAs) Posted() uuid.UUID                  { return uuid.UUID(id) }
func (postedAs) Note(context.Context, uuid.UUID) error { return nil }

// copiedHook is the workflow of a copied webhook, which acts and posts
// the webhook's message first.
func (s *Service) copiedHook(ctx context.Context, id uuid.UUID) (workflows.Workflow, engine.Program, error) {
	w, err := s.p.Store.Workflow(ctx, id)
	if errors.Is(err, workflows.ErrNotFound) {
		return w, engine.Program{}, integrations.ErrBadToken // deleted since it verified
	}
	if err != nil {
		return w, engine.Program{}, err
	}
	prog, err := engine.Parse(w.Definition)
	if err != nil || prog.TriggerKind() != "webhook" || w.Workspace() || w.Personal() || !leadsWithWebhookPost(prog) {
		return w, prog, fmt.Errorf("%w: the webhook's workflow does not post the webhook's message first", integrations.ErrConflict)
	}
	if !w.Acts() {
		return w, prog, fmt.Errorf("%w: the webhook's workflow is paused or disabled", integrations.ErrConflict)
	}
	return w, prog, nil
}

func leadsWithWebhookPost(prog engine.Program) bool {
	first, err := prog.Step(leadPath)
	return err == nil && first.Kind == "post" && first.Fields["message"] == "webhook"
}

// leadData keeps what the old URL took beside the message in the run's
// data, so a retry posts the same.
func leadData(data map[string]string, with integrations.CopiedPost) {
	if with.ThreadRootID != (uuid.UUID{}) {
		data[leadThread] = with.ThreadRootID.String()
	}
	if with.Persona != nil {
		data[leadName], data[leadEmoji] = with.Persona.Name, with.Persona.Emoji
	}
	if with.Mentions {
		data[leadMentions] = "kept"
	}
}

// postedLead is the message an earlier request with the key had the
// workflow post, for its retry: it starts no run.
func (s *Service) postedLead(ctx context.Context, a act, key chat.Once) (chat.MessageView, error) {
	text, _, _ := s.postContent(a)
	place, msg, failed, err := s.ownerPosts(a, text)
	if err != nil || failed != nil {
		return chat.MessageView{}, orElse(err, errNoLeadPost)
	}
	as, failed, err := s.poster(ctx, a, place, &msg)
	if err != nil || failed != nil {
		return chat.MessageView{}, orElse(err, errNoLeadPost)
	}
	return s.p.Chat.Post(as, place, chat.NewMessage{Once: key})
}

// leadChecks checks the leading post as its step will make it, and
// attaches the files as the workflow's account in its place.
func (s *Service) leadChecks(ctx context.Context, a act, attach func(context.Context, uuid.UUID) ([]uuid.UUID, error)) error {
	text, _, ok := s.postContent(a)
	if !ok {
		return integrations.Invalid("body", "an incoming webhook's message")
	}
	place, msg, failed, err := s.ownerPosts(a, text)
	if err != nil || failed != nil {
		return orElse(err, errNoLeadPost)
	}
	if attach == nil {
		return nil
	}
	as, failed, err := s.poster(ctx, a, place, &msg)
	if err != nil || failed != nil {
		return orElse(err, errNoLeadPost)
	}
	ids, err := attach(as, place)
	if err != nil {
		return err
	}
	raw := make([]string, len(ids))
	for i, id := range ids {
		raw[i] = id.String()
	}
	a.r.Data[leadFiles] = strings.Join(raw, ",")
	return nil
}

func orElse(err, otherwise error) error {
	if err != nil {
		return err
	}
	return otherwise
}

// leadRoot is the thread the old URL named for the webhook's message.
func leadRoot(a act) (uuid.UUID, bool) {
	if a.step.Fields["message"] != "webhook" {
		return uuid.UUID{}, false
	}
	root, err := uuid.Parse(a.r.Data[leadThread])
	return root, err == nil
}

// withLead gives the webhook's message the files and the display name
// the old URL took.
func withLead(a act, msg *chat.NewMessage) {
	for raw := range strings.SplitSeq(a.r.Data[leadFiles], ",") {
		if id, err := uuid.Parse(raw); err == nil {
			msg.AttachmentIDs = append(msg.AttachmentIDs, id)
		}
	}
	if name := a.r.Data[leadName]; name != "" {
		msg.Persona = &chat.Persona{Name: name, Emoji: a.r.Data[leadEmoji]}
	}
}
