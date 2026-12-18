// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package slashcommands

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/webhooks"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// CreateCommand registers a slash command; only admins may. The returned
// signing secret is shown once. Commands are privileged: only admins make them.
func (s *Service) CreateCommand(ctx context.Context, in integrations.NewCommand) (integrations.Issued, error) {
	if err := s.RefuseInDemo("a slash command"); err != nil {
		return integrations.Issued{}, err
	}
	p, err := integrations.RequireAdmin(ctx)
	if err != nil {
		return integrations.Issued{}, err
	}
	i, err := newCommand(in)
	if err != nil {
		return integrations.Issued{}, err
	}
	switch _, err := s.Store.CommandByName(ctx, i.Name); {
	case err == nil:
		return integrations.Issued{}, fmt.Errorf("%w: name: taken by another command", integrations.ErrConflict)
	case !errors.Is(err, integrations.ErrNotFound):
		return integrations.Issued{}, err
	}
	if err := s.otherSource(ctx, i.Name); err != nil {
		return integrations.Issued{}, err
	}
	if err := s.CheckTarget(ctx, "url", i.URL, true); err != nil {
		return integrations.Issued{}, err
	}
	account, err := s.Accounts.CreateIntegrationAccount(ctx, i.Name)
	if err != nil {
		return integrations.Issued{}, err
	}
	i.ID, i.AccountID, i.CreatedBy, i.CreatedAt, i.Privileged = uuid.NewV7(), account.ID, p.UserID, s.Now(), true
	_, err = s.ChangeBearer(ctx, &i, i.URL, in.BearerToken)
	var issued integrations.Issued
	if err == nil {
		issued, err = s.Issue(&i)
	}
	if err == nil {
		err = s.Insert(ctx, integrations.CommandsEvent(), i)
	}
	if err != nil {
		return integrations.Issued{}, errors.Join(err, s.DropAccount(ctx, i))
	}
	s.RecordChange(ctx, audit.CommandCreated, i, integrations.BearerOf(i))
	return issued, nil
}

// otherSource refuses a name another module's source has (its Names),
// such as an enabled workflow's command: the menu lists the registered
// commands first, so that one would never run again.
func (s *Service) otherSource(ctx context.Context, name string) error {
	for _, src := range s.sources()[2:] { // after the built-in and the registered
		names, err := src.Names(ctx)
		if err != nil {
			return err
		}
		if slices.Contains(names, name) {
			return fmt.Errorf("%w: name: another command has it", integrations.ErrConflict)
		}
	}
	return nil
}

func newCommand(in integrations.NewCommand) (integrations.Integration, error) {
	name, err := integrations.NormalizeCommandName(in.Name)
	if err != nil {
		return integrations.Integration{}, err
	}
	if module.IsSlashBuiltin(name) {
		return integrations.Integration{}, fmt.Errorf("%w: name: a built-in command has it", integrations.ErrConflict)
	}
	i := integrations.Integration{Kind: integrations.KindCommand, Name: name}
	err = applyChange(&i, integrations.CommandChange{Description: &in.Description, ArgumentHint: &in.ArgumentHint, URL: &in.URL, Visibility: &in.Visibility})
	return i, err
}

// applyChange applies what changes of a command to i.
func applyChange(i *integrations.Integration, c integrations.CommandChange) error {
	var err error
	if c.Description != nil {
		if i.Description, err = integrations.NormalizeText("description", *c.Description, 1, 200); err != nil {
			return err
		}
	}
	if c.ArgumentHint != nil {
		if i.ArgumentHint, err = integrations.NormalizeText("argumentHint", *c.ArgumentHint, 0, 100); err != nil {
			return err
		}
	}
	if c.URL != nil {
		if i.URL, err = integrations.CheckURL("url", *c.URL); err != nil {
			return err
		}
	}
	if c.Visibility != nil {
		if !integrations.ValidVisibility(*c.Visibility) {
			return integrations.Invalid("visibility", "public or private")
		}
		i.Visibility = *c.Visibility
	}
	return nil
}

// RegisteredCommands lists the slash commands, for admins.
func (s *Service) RegisteredCommands(ctx context.Context) ([]integrations.Integration, error) {
	if _, err := integrations.RequireAdmin(ctx); err != nil {
		return nil, err
	}
	return s.Store.Commands(ctx)
}

func (s *Service) command(ctx context.Context, id uuid.UUID) (integrations.Integration, error) {
	if _, err := integrations.RequireAdmin(ctx); err != nil {
		return integrations.Integration{}, err
	}
	i, err := s.Store.IntegrationByID(ctx, id)
	if err == nil && i.Kind != integrations.KindCommand {
		err = integrations.ErrNotFound
	}
	return i, err
}

// UpdateCommand changes a slash command.
func (s *Service) UpdateCommand(ctx context.Context, id uuid.UUID, change integrations.CommandChange) (integrations.Integration, error) {
	i, err := s.command(ctx, id)
	if err != nil {
		return integrations.Integration{}, err
	}
	old := i.URL
	if err := applyChange(&i, change); err != nil {
		return integrations.Integration{}, err
	}
	bearer, err := s.ChangeBearer(ctx, &i, old, change.BearerToken)
	if err != nil {
		return integrations.Integration{}, err
	}
	if err := s.CheckTarget(ctx, "url", i.URL, true); err != nil {
		return integrations.Integration{}, err
	}
	if err := s.Update(ctx, integrations.CommandsEvent(), i); err != nil {
		return integrations.Integration{}, err
	}
	s.RecordChange(ctx, audit.CommandUpdated, i, bearer)
	return i, nil
}

// RotateCommandSecret replaces a command's signing secret.
func (s *Service) RotateCommandSecret(ctx context.Context, id uuid.UUID) (integrations.Issued, error) {
	i, err := s.command(ctx, id)
	if err != nil {
		return integrations.Issued{}, err
	}
	issued, err := s.Issue(&i)
	if err != nil {
		return integrations.Issued{}, err
	}
	if err := s.Store.UpdateSecret(ctx, i.ID, nil, i.SecretSalt); err != nil {
		return integrations.Issued{}, err
	}
	s.RecordIntegration(ctx, audit.CommandSecretRotated, i)
	return issued, nil
}

// DeleteCommand removes a slash command and its call log; its account is
// disabled, and its answers stay.
func (s *Service) DeleteCommand(ctx context.Context, id uuid.UUID) error {
	i, err := s.command(ctx, id)
	if err != nil {
		return err
	}
	if err := s.Delete(ctx, integrations.CommandsEvent(), i); err != nil {
		return err
	}
	if err := s.DropAccount(ctx, i); err != nil {
		return err
	}
	s.RecordIntegration(ctx, audit.CommandDeleted, i)
	return nil
}

// CommandDeliveries lists a command's calls, for admins.
func (s *Service) CommandDeliveries(ctx context.Context, id, before uuid.UUID, limit int) (chat.Page[integrations.Delivery], error) {
	if _, err := s.command(ctx, id); err != nil {
		return chat.Page[integrations.Delivery]{}, err
	}
	return s.Deliveries(ctx, id, before, limit)
}

// registered are the commands admins registered for integrations.
type registered struct{ s *Service }

// Commands implements CommandSource: every registered command, in a
// channel whose text the server can read and that takes messages.
func (r registered) Commands(ctx context.Context, at module.SlashContext) ([]module.SlashCommand, error) {
	if at.Channel.Encrypted || at.Channel.Archived() {
		return nil, nil
	}
	list, err := r.s.Store.Commands(ctx)
	out := make([]module.SlashCommand, 0, len(list))
	for _, i := range list {
		out = append(out, module.SlashCommand{Name: i.Name, Description: i.Description, ArgumentHint: i.ArgumentHint, Source: module.SlashIntegration})
	}
	return out, err
}

// Names implements module.SlashCommands: every registered command, also
// those listed in no channel.
func (r registered) Names(ctx context.Context) ([]string, error) {
	list, err := r.s.Store.Commands(ctx)
	out := make([]string, len(list))
	for i, c := range list {
		out[i] = c.Name
	}
	return out, err
}

// commandPayload is what a command's URL receives.
type commandPayload struct {
	Type         string    `json:"type"`
	DeliveryID   uuid.UUID `json:"deliveryId"`
	Command      string    `json:"command"`
	Arguments    string    `json:"arguments"`
	ChannelID    uuid.UUID `json:"channelId"`
	ChannelName  string    `json:"channelName,omitempty"`
	UserID       uuid.UUID `json:"userId"`
	ThreadRootID uuid.UUID `json:"threadRootId,omitzero"`
	Visibility   string    `json:"visibility"`
}

// Run implements CommandSource: it calls the command's URL, logs the
// call without content and posts or returns the answer.
func (r registered) Run(ctx context.Context, at module.SlashContext, run module.SlashRun) (module.SlashResult, bool, error) {
	i, err := r.s.Store.CommandByName(ctx, run.Name)
	if errors.Is(err, integrations.ErrNotFound) {
		return module.SlashResult{}, false, nil
	}
	if err != nil {
		return module.SlashResult{}, true, err
	}
	if at.Channel.Encrypted || at.Channel.Archived() {
		return module.SlashResult{}, true, integrations.ErrForbidden
	}
	// The caller asks it to say something in the conversation: one who may
	// not post there (an announcement channel's reader) sets off nothing
	// outside either.
	if err := r.s.Chat.CanPost(ctx, at.Channel.ID, chat.NewMessage{ThreadRootID: run.ThreadRootID}); err != nil {
		return module.SlashResult{}, true, err
	}
	// The call is an invocation of the command's agent (ADR 0040): open
	// while its answer posts, so the answer counts its hops.
	invocation := uuid.NewV7()
	fired, err := r.s.Invocations.Fire(ctx, invocations.Firing{
		ID: invocation, Agent: i.AccountID, Asker: at.Caller.UserID, Channel: at.Channel.ID, Trigger: invocations.TriggerCommand,
	})
	if err != nil {
		return module.SlashResult{}, true, err
	}
	if !fired {
		return module.SlashResult{}, true, fmt.Errorf("%w: /%s: the chain of agents is too deep", integrations.ErrConflict, i.Name)
	}
	result, err := r.callAndAnswer(ctx, at, i, run, invocation)
	return result, true, err
}

// callAndAnswer calls the command's service and posts its answer, then
// closes its invocation: delivered once the call reached the service,
// whatever became of its answer, else failed. The close is deferred, so
// it runs on a panic too, and it outlives a canceled request: an open
// firing would raise the depth of the command's messages for good.
func (r registered) callAndAnswer(
	ctx context.Context, at module.SlashContext, i integrations.Integration, run module.SlashRun, invocation uuid.UUID,
) (result module.SlashResult, err error) {
	var answer called
	defer func() {
		err = errors.Join(err, r.s.Invocations.Delivered(context.WithoutCancel(ctx), invocation, answer.delivered))
	}()
	answer, err = r.call(ctx, at, i, run, invocation)
	if err != nil {
		return module.SlashResult{}, err
	}
	return r.answer(ctx, at, i, run, answer.markdown)
}

// called is what a command's service answered, and whether its call was
// delivered.
type called struct {
	markdown  string
	delivered bool
}

// call sends the signed request and records it in the command's log
// under its invocation.
func (r registered) call(
	ctx context.Context, at module.SlashContext, i integrations.Integration, run module.SlashRun, invocation uuid.UUID,
) (called, error) {
	now := r.s.Now()
	d := integrations.Delivery{
		ID: uuid.NewV7(), IntegrationID: i.ID, ChannelID: at.Channel.ID, InvocationID: invocation, Attempts: 1, CreatedAt: now, UpdatedAt: now,
	}
	body, err := json.Marshal(commandPayload{
		Type: "command", DeliveryID: d.ID, Command: i.Name, Arguments: run.Arguments, ChannelID: at.Channel.ID,
		ChannelName: at.Channel.Name, UserID: at.Caller.UserID, ThreadRootID: run.ThreadRootID, Visibility: string(i.Visibility),
	})
	if err != nil {
		return called{}, err
	}
	resp, err := r.s.hooks.Send(ctx, i, body, d.ID)
	d.Status, d.StatusCode = egress.DeliveryDelivered, resp.Status
	if err != nil {
		d.Status, d.Error = egress.DeliveryFailed, egress.Failure(resp.Status, err)
	}
	out := called{delivered: err == nil}
	if _, logErr := r.s.Store.InsertDelivery(ctx, d); logErr != nil {
		return out, logErr
	}
	if err != nil {
		return out, fmt.Errorf("%w: /%s: %s", integrations.ErrUnavailable, i.Name, d.Error)
	}
	var rep webhooks.Reply
	if len(resp.Body) > 0 && json.Unmarshal(resp.Body, &rep) != nil {
		return out, fmt.Errorf("%w: /%s: the answer is not JSON", integrations.ErrUnavailable, i.Name)
	}
	out.markdown = rep.Body()
	return out, nil
}

// answer posts a public answer as the command's account, which joins the
// channel on its first answer there. A direct conversation has fixed
// members, so the answer goes to the caller alone there; so does a
// private command's.
func (r registered) answer(
	ctx context.Context, at module.SlashContext, i integrations.Integration, run module.SlashRun, markdown string,
) (module.SlashResult, error) {
	if i.Visibility == module.SlashPrivate || markdown == "" || at.Channel.Kind == chat.KindDirect {
		return module.SlashResult{Visibility: module.SlashPrivate, Markdown: markdown}, nil
	}
	if err := r.join(ctx, at.Channel.ID, i.AccountID); err != nil {
		return module.SlashResult{}, err
	}
	m, err := r.s.Post(ctx, i, at.Channel.ID, chat.NewMessage{Markdown: markdown, ThreadRootID: run.ThreadRootID})
	if err != nil {
		return module.SlashResult{}, err
	}
	return module.SlashResult{Visibility: module.SlashPublic, MessageID: m.ID}, nil
}

// join adds the command's account to the channel, as the caller, unless
// it is a member already.
func (r registered) join(ctx context.Context, channelID, accountID uuid.UUID) error {
	members, err := r.s.Chat.Members(ctx, channelID)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(members, func(m chat.Member) bool { return m.UserID == accountID }) {
		return nil
	}
	_, err = r.s.Chat.AddMember(ctx, channelID, accountID)
	return err
}
