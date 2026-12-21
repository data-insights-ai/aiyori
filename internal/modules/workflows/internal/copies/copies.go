// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package copies copies, on the upgrade to 0.5.0, every incoming and
// outgoing webhook, event rule and recurring task into a workflow of its
// id (docs/adr/0037-workflows.md, "Integrations, event rules and
// recurring tasks become workflows"), by itself and with no step of the
// operator's. Each api replica runs it at start and in a round: what is
// copied is marked so at its source, a copy that runs again or after an
// interruption finds the workflow there (its id) and only marks it, and
// two replicas at once add one.
package copies

import (
	"context"
	"errors"
	"fmt"
	"strings"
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
	InsertCopy(ctx context.Context, c workflows.Copy) (bool, error)
}

// Webhooks hands over the incoming and outgoing webhooks; the
// integrations module's service is one.
type Webhooks interface {
	Uncopied(ctx context.Context, after uuid.UUID, limit int) ([]integrations.Integration, error)
	MarkCopied(ctx context.Context, id uuid.UUID) error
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

// Ports are what the copy uses. Rules may be nil: without the assistant
// module nothing of it waits.
type Ports struct {
	Store    Store
	Webhooks Webhooks
	Rules    module.Copies
	Accounts Accounts
	Directs  Directs
	Now      func() time.Time
}

// Service copies.
type Service struct{ p Ports }

// NewService returns the copy on p.
func NewService(p Ports) *Service { return &Service{p: p} }

// page is how many sources one read takes.
const page = 100

var zero uuid.UUID

// Copy copies what is not copied yet and returns how many it copied.
func (s *Service) Copy(ctx context.Context) (int, error) {
	hooks, err := s.webhooks(ctx)
	if s.p.Rules == nil {
		return hooks, err
	}
	rules, rulesErr := s.rules(ctx)
	tasks, tasksErr := s.tasks(ctx)
	return hooks + rules + tasks, errors.Join(err, rulesErr, tasksErr)
}

func (s *Service) webhooks(ctx context.Context) (int, error) {
	// One source that fails is tried again in the next round; the others
	// are copied meanwhile.
	n, errs := 0, []error(nil)
	for after := zero; ; {
		list, err := s.p.Webhooks.Uncopied(ctx, after, page)
		if err != nil {
			return n, errors.Join(append(errs, err)...)
		}
		for _, i := range list {
			after = i.ID
			if err := s.webhook(ctx, i); err != nil {
				errs = append(errs, fmt.Errorf("copy webhook %s: %w", i.ID, err))
				continue
			}
			n++
		}
		if len(list) < page {
			return n, errors.Join(errs...)
		}
	}
}

// webhook copies an incoming or outgoing webhook into a workflow of its
// channel, owned by its creator, paused as it paused, posting as its
// account, whose keys go; its calls confirmed as their creator set them
// up in a session. Only then it is marked copied: until then it fires
// itself.
func (s *Service) webhook(ctx context.Context, i integrations.Integration) error {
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
	if err := s.insert(ctx, workflows.Copy{Workflow: w, Confirmed: true, Place: i.ChannelID}); err != nil {
		return err
	}
	err := s.p.Accounts.AdoptForWorkflow(ctx, i.AccountID)
	if err != nil && !errors.Is(err, identity.ErrNotFound) && !errors.Is(err, identity.ErrForbidden) {
		return err
	}
	return s.p.Webhooks.MarkCopied(ctx, i.ID)
}

func (s *Service) rules(ctx context.Context) (int, error) {
	// One source that fails is tried again in the next round; the others
	// are copied meanwhile.
	n, errs := 0, []error(nil)
	for after := zero; ; {
		list, err := s.p.Rules.UncopiedRules(ctx, after, page)
		if err != nil {
			return n, errors.Join(append(errs, err)...)
		}
		for _, r := range list {
			w := s.workflow(r.ID, r.Name, rule(r))
			w.ChannelID, w.OwnerID, w.Enabled = r.ChannelID, r.CreatedBy, !r.Paused && r.CreatedBy != zero
			if r.CreatedBy == zero {
				w.PausedReason = workflows.ErrorOwnerLost
			}
			after = r.ID
			err := s.insert(ctx, workflows.Copy{Workflow: w})
			if err == nil {
				err = s.p.Rules.MarkCopied(ctx, r.ID)
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("copy event rule %s: %w", r.ID, err))
				continue
			}
			n++
		}
		if len(list) < page {
			return n, errors.Join(errs...)
		}
	}
}

func (s *Service) tasks(ctx context.Context) (int, error) {
	// One source that fails is tried again in the next round; the others
	// are copied meanwhile.
	n, errs := 0, []error(nil)
	for after := zero; ; {
		list, err := s.p.Rules.UncopiedTasks(ctx, after, page)
		if err != nil {
			return n, errors.Join(append(errs, err)...)
		}
		for _, t := range list {
			after = t.ID
			if err := s.task(ctx, t); err != nil {
				errs = append(errs, fmt.Errorf("copy recurring task %s: %w", t.ID, err))
				continue
			}
			n++
		}
		if len(list) < page {
			return n, errors.Join(errs...)
		}
	}
}

// task copies a recurring task into its person's own workflow, whose
// agent answers in their direct conversation with the assistant, as the
// task did. A person who can no longer open it gets the workflow paused,
// as the task ran no more for them.
func (s *Service) task(ctx context.Context, t module.CopiedTask) error {
	dm, err := s.direct(ctx, t)
	if err != nil {
		return err
	}
	w := s.workflow(t.ID, taskName(t.Instruction), task(t, dm))
	w.Scope, w.OwnerID, w.Enabled = workflows.ScopePerson, t.UserID, dm != ""
	if dm == "" {
		w.PausedReason = workflows.ErrorOwnerLost
	}
	if err := s.insert(ctx, workflows.Copy{Workflow: w}); err != nil {
		return err
	}
	return s.p.Rules.MarkCopied(ctx, t.ID)
}

// direct is the person's direct conversation with the task's assistant,
// opened as they would; "" when they may no longer open it.
func (s *Service) direct(ctx context.Context, t module.CopiedTask) (string, error) {
	p, err := s.p.Accounts.PrincipalOf(ctx, t.UserID, zero)
	if refused(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	c, err := s.p.Directs.OpenDirect(identity.WithPrincipal(ctx, p), []uuid.UUID{t.AssistantID})
	if refused(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return c.ID.String(), nil
}

func refused(err error) bool {
	for _, r := range []error{identity.ErrNotFound, identity.ErrUnauthenticated, identity.ErrForbidden, chat.ErrNotFound, chat.ErrForbidden, chat.ErrInvalidInput} {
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
func (s *Service) insert(ctx context.Context, c workflows.Copy) error {
	base := strings.TrimSpace(c.Workflow.Name)
	for n := 1; n <= maxSuffixes; n++ {
		c.Workflow.Name = numbered(base, n)
		_, err := s.p.Store.InsertCopy(ctx, c)
		if !errors.Is(err, workflows.ErrNameTaken) {
			return err
		}
	}
	return fmt.Errorf("%w: no free name for %q", workflows.ErrConflict, base)
}

// numbered is name, or name with " (n)" after it, within the longest name.
func numbered(name string, n int) string {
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

// taskName names a recurring task's workflow by the start of its
// instruction.
func taskName(instruction string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(instruction), "\n")
	if first == "" {
		return "Recurring task"
	}
	return first
}
