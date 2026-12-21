// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package copies copies, on the upgrade to 0.5.0, every incoming and
// outgoing webhook, event rule and recurring task into a workflow of its
// id (docs/adr/0037-workflows.md, "Integrations, event rules and
// recurring tasks become workflows"), by itself and with no step of the
// operator's. Each api replica runs it at start and in a round: a source
// is marked copied and its workflow stored in one transaction under the
// copy lock of its id, so a copy interrupted leaves nothing and two
// replicas at once add one. From then on the source is what its workflow
// is (reconcile.go).
package copies

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// Store keeps the copies; the workflows store is one.
type Store interface {
	InCopy(ctx context.Context, id uuid.UUID, fn func(ctx context.Context) error) error
	InsertCopy(ctx context.Context, c workflows.Copy) (bool, error)
	CopyOf(ctx context.Context, id uuid.UUID) (workflows.CopyState, error)
	DropHeldCopy(ctx context.Context, id uuid.UUID, ev workflows.Event) (bool, error)
	EndCopy(ctx context.Context, id uuid.UUID) error
	CopyIDs(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error)
}

// Webhooks hands over the incoming and outgoing webhooks and the
// commands; the integrations module's service is one.
type Webhooks interface {
	Uncopied(ctx context.Context, after uuid.UUID, limit int) ([]integrations.Integration, error)
	MarkCopiedAsRead(ctx context.Context, i integrations.Integration) error
	CopiedSources(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error)
	CopySource(ctx context.Context, id uuid.UUID) (module.CopySource, error)
	SetCopySource(ctx context.Context, id uuid.UUID, to module.CopySource, by uuid.UUID, mayReachInternal bool) error
}

// Accounts makes an integration's account its workflow's and rebuilds a
// person to open their direct conversation; identity answers it.
type Accounts interface {
	AdoptForWorkflow(ctx context.Context, accountID uuid.UUID) error
	PrincipalOf(ctx context.Context, userID, keyID uuid.UUID) (identity.Principal, error)
}

// Directs opens the caller's direct conversation; chat's channels part
// answers it.
type Directs interface {
	OpenDirect(ctx context.Context, others []uuid.UUID) (chat.ChannelView, error)
}

// Channels says whether the person in ctx reaches a channel; chat answers
// it.
type Channels interface {
	Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
}

// Ports are what the copy uses. Rules may be nil: without the assistant module
// module nothing of it waits.
type Ports struct {
	Store    Store
	Webhooks Webhooks
	Rules    module.Copies
	Accounts Accounts
	Directs  Directs
	Channels Channels
	Now      func() time.Time
}

// Service copies.
type Service struct {
	p          Ports
	privileges atomic.Pointer[Privileges]
}

// NewService returns the copy on p.
func NewService(p Ports) *Service { return &Service{p: p} }

// page is how many sources one read takes.
const page = 100

var zero uuid.UUID

// Copy copies what is not copied yet, then sets each copied source as its
// copy is (reconcile), and returns how many it copied or set.
func (s *Service) Copy(ctx context.Context) (int, error) {
	n, err := s.copy(ctx)
	settled, settleErr := s.reconcile(ctx)
	return n + settled, errors.Join(err, settleErr)
}

func (s *Service) copy(ctx context.Context) (int, error) {
	hooks, err := each(ctx, "webhook", s.p.Webhooks.Uncopied, func(i integrations.Integration) uuid.UUID { return i.ID }, s.webhook)
	if s.p.Rules == nil {
		return hooks, err
	}
	rules, rulesErr := each(ctx, "event rule", s.p.Rules.UncopiedRules, func(r module.CopiedRule) uuid.UUID { return r.ID }, s.rule)
	tasks, tasksErr := each(ctx, "recurring task", s.p.Rules.UncopiedTasks, func(t module.CopiedTask) uuid.UUID { return t.ID }, s.task)
	return hooks + rules + tasks, errors.Join(err, rulesErr, tasksErr)
}

// each copies every source list gives, a page at a time by id. One that
// fails is tried again in the next round; the others are copied
// meanwhile.
func each[T any](
	ctx context.Context, kind string, list func(context.Context, uuid.UUID, int) ([]T, error), id func(T) uuid.UUID,
	copyOne func(context.Context, T) error,
) (int, error) {
	n, errs := 0, []error(nil)
	for after := zero; ; {
		sources, err := list(ctx, after, page)
		if err != nil {
			return n, errors.Join(append(errs, err)...)
		}
		for _, src := range sources {
			after = id(src)
			if err := copyOne(ctx, src); err != nil {
				errs = append(errs, fmt.Errorf("copy %s %s: %w", kind, after, err))
				continue
			}
			n++
		}
		if len(sources) < page {
			return n, errors.Join(errs...)
		}
	}
}

// webhook copies an incoming or outgoing webhook into a workflow of its
// channel, owned by its creator, paused as it paused, posting as its
// account, whose keys go; its calls confirmed as their creator set them
// up in a session.
func (s *Service) webhook(ctx context.Context, i integrations.Integration) error {
	if i.Kind == integrations.KindCommand {
		return s.command(ctx, i)
	}
	def := incoming(i)
	if i.Kind == integrations.KindOutgoing {
		def = outgoing(i)
	}
	w := s.workflow(i.ID, i.Name, def)
	w.ChannelID, w.OwnerID, w.AccountID = i.ChannelID, i.CreatedBy, i.AccountID
	w.Enabled = i.PausedAt == nil
	if !w.Enabled {
		w.PausedReason = workflows.ErrorOwnerLost
	}
	// Its account keeps no key before the copy counts: one gone has none.
	if err := s.p.Accounts.AdoptForWorkflow(ctx, i.AccountID); err != nil && !errors.Is(err, identity.ErrNotFound) {
		return err
	}
	return s.settle(ctx, workflows.Copy{Workflow: w, Confirmed: true, Place: i.ChannelID}, s.markWebhook(i))
}

// command copies a registered slash command into a workspace workflow
// whose command works in every channel, as the command did, with no
// owner, as every workspace workflow, posting as the command's account,
// whose keys go; enabled by the admin who registered it, its calls
// confirmed by the upgrade (ByUpgrade): they ran before, whoever is
// admin now.
func (s *Service) command(ctx context.Context, i integrations.Integration) error {
	w := s.workflow(i.ID, i.Description, commandDefinition(i))
	w.Scope, w.AccountID, w.Enabled = workflows.ScopeWorkspace, i.AccountID, true
	if err := s.p.Accounts.AdoptForWorkflow(ctx, i.AccountID); err != nil && !errors.Is(err, identity.ErrNotFound) {
		return err
	}
	return s.settle(ctx, workflows.Copy{Workflow: w, Confirmed: true, By: i.CreatedBy}, s.markWebhook(i))
}

// rule copies an event rule into a workflow of its channel, owned by its
// creator and held as it paused (sourcePaused); one whose creator was
// erased waits paused for someone to enable it.
func (s *Service) rule(ctx context.Context, r module.CopiedRule) error {
	w := s.workflow(r.ID, r.Name, rule(r))
	w.ChannelID, w.OwnerID, w.Enabled = r.ChannelID, r.CreatedBy, !r.Paused && r.CreatedBy != zero
	switch {
	case r.CreatedBy == zero:
		w.PausedReason = workflows.ErrorOwnerLost
	case r.Paused:
		w.PausedReason = workflows.ErrorSourcePaused
	}
	return s.settle(ctx, workflows.Copy{Workflow: w}, s.markSource(r.ID, r.Read))
}

// task copies a recurring task into its person's own workflow, whose
// agent answers in their direct conversation with the agent, as the
// task did. A person who can no longer open it gets the workflow paused,
// as the task ran no more for them.
func (s *Service) task(ctx context.Context, t module.CopiedTask) error {
	dm, err := s.direct(ctx, t)
	if err != nil {
		return err
	}
	w := s.workflow(t.ID, TaskName(t.Instruction), TaskDefinition(t, dm))
	w.Scope, w.OwnerID, w.Enabled = workflows.ScopePerson, t.UserID, dm != "" && !t.Bounded
	switch {
	case dm == "":
		w.PausedReason = workflows.ErrorOwnerLost
	case t.Bounded:
		w.PausedReason = workflows.ErrorReview
	}
	c := workflows.Copy{Workflow: w}
	if w.PausedReason == workflows.ErrorReview {
		// Its person is told, and it waits in their Waiting for you list.
		c.Notices = workflows.PausedNotice(w, workflows.ErrorReview, w.CreatedAt)
	}
	return s.settle(ctx, c, s.markSource(t.ID, t.Read))
}

// direct is the person's direct conversation with the task's agent,
// opened as they would; "" when they may no longer open it.
func (s *Service) direct(ctx context.Context, t module.CopiedTask) (string, error) {
	p, err := s.p.Accounts.PrincipalOf(ctx, t.UserID, zero)
	if refused(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	c, err := s.p.Directs.OpenDirect(identity.WithPrincipal(ctx, p), []uuid.UUID{t.AgentID})
	if refused(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return c.ID.String(), nil
}

func refused(err error) bool {
	refusals := []error{
		identity.ErrNotFound, identity.ErrUnauthenticated, identity.ErrForbidden, chat.ErrNotFound, chat.ErrForbidden, chat.ErrInvalidInput,
	}
	for _, r := range refusals {
		if errors.Is(err, r) {
			return true
		}
	}
	return false
}

func (s *Service) workflow(id uuid.UUID, name string, def []byte) workflows.Workflow {
	return workflows.Workflow{
		ID: id, Scope: workflows.ScopeChannel, Name: name, Version: 1, Definition: def, CreatedAt: s.p.Now(),
	}
}

// maxSuffixes is how many names with a number after the source's the
// copy tries before it gives up on one: the channel or person holds that
// many workflows of the name already.
const maxSuffixes = 100

// insert stores c under its source's name, else that name with the
// first number free after it.
func (s *Service) insert(ctx context.Context, c workflows.Copy) (bool, error) {
	base := strings.TrimSpace(c.Workflow.Name)
	for n := 1; n <= maxSuffixes; n++ {
		c.Workflow.Name = Numbered(base, n)
		added, err := s.p.Store.InsertCopy(ctx, c)
		if !errors.Is(err, workflows.ErrNameTaken) {
			return added, err
		}
	}
	return false, fmt.Errorf("%w: no free name for %q", workflows.ErrConflict, base)
}

// Numbered is name, or name with " (n)" after it, within the longest name.
func Numbered(name string, n int) string {
	suffix := ""
	if n > 1 {
		suffix = fmt.Sprintf(" (%d)", n)
	}
	limit := workflows.MaxNameLen - utf8.RuneCountInString(suffix)
	if r := []rune(name); len(r) > limit {
		name = strings.TrimSpace(string(r[:limit]))
	}
	return name + suffix
}

// TaskName names a recurring task's workflow by the start of its
// instruction.
func TaskName(instruction string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(instruction), "\n")
	if first == "" {
		return "Recurring task"
	}
	return first
}

// errChanged: a source changed through its own operations while it was
// copied, so it stays unmarked and the next round copies it again.
var errChanged = errors.New("it changed while it was copied; the next round copies it again")

// markWebhook marks i copied as the copy read it.
func (s *Service) markWebhook(i integrations.Integration) func(context.Context) error {
	return func(ctx context.Context) error {
		err := s.p.Webhooks.MarkCopiedAsRead(ctx, i)
		if errors.Is(err, integrations.ErrNotFound) {
			return module.ErrCopySourceGone
		}
		return err
	}
}

// markSource marks the rule or task id copied as the copy read it.
func (s *Service) markSource(id uuid.UUID, read string) func(context.Context) error {
	return func(ctx context.Context) error {
		marked, err := s.p.Rules.MarkCopied(ctx, id, read)
		if err == nil && !marked {
			err = errChanged
		}
		return err
	}
}
