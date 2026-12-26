// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying_test

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// flows answers as workflows: a channel's owner creates one, and a name
// is taken once in a channel and once among a person's own.
type flows struct {
	mu       sync.Mutex
	channels *chats
	created  []workflows.Request
	all      map[uuid.UUID]workflows.Workflow
	// held are the names by who holds them.
	held    map[uuid.UUID][]string
	deleted []uuid.UUID
	// unseen are those the caller does not find, though they are there.
	unseen []uuid.UUID
	// fails fails creating, failsUpdate updating and failsDelete deleting.
	fails, failsUpdate, failsDelete error
	// afterCreate runs once a workflow is created: a test cancels the
	// request there.
	afterCreate func()
	// beforeDelete runs in Delete.
	beforeDelete func()
}

func (f *flows) MayCreate(ctx context.Context, r workflows.Request, taken ...string) (string, error) {
	if r.Scope != workflows.ScopePerson {
		if role, _ := f.channels.role(r.ChannelID, caller(ctx).UserID); role != chat.RoleOwner {
			return "", workflows.ErrForbidden
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	name := r.Name
	for n := 2; slices.Contains(taken, name) || slices.Contains(f.held[holder(ctx, r)], name); n++ {
		if r.Scope != workflows.ScopePerson {
			return "", workflows.ErrNameTaken
		}
		name = workflows.Numbered(r.Name, n)
	}
	return name, nil
}

// holder is who holds r's name: its channel, or the person whose own it is.
func holder(ctx context.Context, r workflows.Request) uuid.UUID {
	if r.Scope == workflows.ScopePerson {
		return caller(ctx).UserID
	}
	return r.ChannelID
}

func (f *flows) Validate(context.Context, workflows.Request) (workflows.Validation, error) {
	return workflows.Validation{Payers: []workflows.Payer{{StepID: "summary", Side: workflows.SideChannel}}}, nil
}

func (f *flows) ValidateInNewChannel(ctx context.Context, r workflows.Request) (workflows.Validation, error) {
	return f.Validate(ctx, r)
}

func (f *flows) Create(ctx context.Context, r workflows.Request) (workflows.Workflow, error) {
	if name, err := f.MayCreate(ctx, r); err != nil || name != r.Name {
		return workflows.Workflow{}, cmp.Or(err, workflows.ErrNameTaken)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fails != nil {
		return workflows.Workflow{}, f.fails
	}
	f.created = append(f.created, r)
	if f.held == nil {
		f.held, f.all = map[uuid.UUID][]string{}, map[uuid.UUID]workflows.Workflow{}
	}
	f.held[holder(ctx, r)] = append(f.held[holder(ctx, r)], r.Name)
	w := workflows.Workflow{
		ID: uuid.NewV7(), Scope: r.Scope, ChannelID: r.ChannelID, Name: r.Name, Definition: r.Definition,
		Enabled: r.Enabled == nil || *r.Enabled, Version: 1, Manageable: true, OwnerID: caller(ctx).UserID,
	}
	f.all[w.ID] = w
	if f.afterCreate != nil {
		f.afterCreate()
	}
	return w, nil
}

// Get answers as the workflows module: a person's own only to them.
func (f *flows) Get(ctx context.Context, id uuid.UUID) (workflows.Workflow, error) {
	there, _ := f.Exists(ctx, id)
	f.mu.Lock()
	defer f.mu.Unlock()
	w := f.all[id]
	if !there || slices.Contains(f.unseen, id) || w.Personal() && w.OwnerID != caller(ctx).UserID {
		return workflows.Workflow{}, workflows.ErrNotFound
	}
	return w, nil
}

func (f *flows) Exists(_ context.Context, id uuid.UUID) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.all[id]
	return ok && !slices.Contains(f.deleted, id), nil
}

// person changes the workflow id as somebody does in the web app.
func (f *flows) person(id uuid.UUID, change func(w *workflows.Workflow)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w := f.all[id]
	change(&w)
	f.all[id] = w
}

func (f *flows) Update(ctx context.Context, id uuid.UUID, ch workflows.Change) (workflows.Workflow, error) {
	w, err := f.Get(ctx, id)
	if err != nil {
		return w, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failsUpdate != nil {
		return workflows.Workflow{}, f.failsUpdate
	}
	if ch.Version != w.Version || ch.Named != nil && *ch.Named != w.Name {
		return workflows.Workflow{}, workflows.ErrStale
	}
	w.Name = *cmp.Or(ch.Name, &w.Name)
	if ch.Enabled != nil {
		w.Enabled, w.PausedReason = *ch.Enabled, ""
	}
	if ch.Definition != nil {
		w.Definition, w.OwnerID, w.Version = ch.Definition, caller(ctx).UserID, w.Version+1
	}
	f.all[id] = w
	return w, nil
}

// Delete answers as the workflows module, which refuses a canceled
// context as its store does.
func (f *flows) Delete(ctx context.Context, id uuid.UUID) error {
	if f.beforeDelete != nil {
		f.beforeDelete()
	}
	if err := cmp.Or(ctx.Err(), f.failsDelete); err != nil {
		return err
	}
	if _, err := f.Get(ctx, id); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleted = append(f.deleted, id)
	return nil
}

func (f *flows) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.created)
}
