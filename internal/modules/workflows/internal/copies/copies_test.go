// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package copies_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/copies"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

var now = time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)

// sources is what the release before left: webhooks, rules and tasks,
// with what the copy marked copied.
type sources struct {
	hooks     []integrations.Integration
	rules     []module.CopiedRule
	tasks     []module.CopiedTask
	copied    []uuid.UUID
	adopted   []uuid.UUID
	retired   map[uuid.UUID]bool // true: deleted
	failMark  int                // how many marks fail, as an interrupted copy
	gone      uuid.UUID          // a person who may no longer sign in
	resumed   []uuid.UUID        // the sources ResumeCopy resumed
	resumedBy []uuid.UUID        // who resumed each webhook
	onMark    func()             // an edit through the source's own operations, before its next mark
}

func (s *sources) Uncopied(_ context.Context, after uuid.UUID, limit int) ([]integrations.Integration, error) {
	return uncopied(s.hooks, s.copied, after, limit, func(i integrations.Integration) uuid.UUID { return i.ID }), nil
}

func (s *sources) UncopiedRules(_ context.Context, after uuid.UUID, limit int) ([]module.CopiedRule, error) {
	return uncopied(s.rules, s.copied, after, limit, func(r module.CopiedRule) uuid.UUID { return r.ID }), nil
}

func (s *sources) UncopiedTasks(_ context.Context, after uuid.UUID, limit int) ([]module.CopiedTask, error) {
	return uncopied(s.tasks, s.copied, after, limit, func(t module.CopiedTask) uuid.UUID { return t.ID }), nil
}

func uncopied[T any](all []T, copied []uuid.UUID, after uuid.UUID, limit int, id func(T) uuid.UUID) []T {
	var out []T
	for _, x := range all {
		if !slices.Contains(copied, id(x)) && after.Compare(id(x)) < 0 && len(out) < limit {
			out = append(out, x)
		}
	}
	return out
}

// mark marks id copied, unless a failMark interrupts it.
func (s *sources) mark(id uuid.UUID) error {
	if s.failMark > 0 {
		s.failMark--
		return errInterrupted
	}
	if !slices.Contains(s.copied, id) {
		s.copied = append(s.copied, id)
	}
	return nil
}

func (s *sources) AdoptForWorkflow(_ context.Context, id uuid.UUID) error {
	s.adopted = append(s.adopted, id)
	return nil
}

func (s *sources) PrincipalOf(_ context.Context, userID, _ uuid.UUID) (identity.Principal, error) {
	if userID == s.gone {
		return identity.Principal{}, identity.ErrUnauthenticated
	}
	return identity.Principal{UserID: userID}, nil
}

// dms are the direct conversations opened, by agent.
var dms = map[uuid.UUID]uuid.UUID{}

func (s *sources) OpenDirect(ctx context.Context, others []uuid.UUID) (chat.ChannelView, error) {
	if _, err := identity.PrincipalFrom(ctx); err != nil {
		return chat.ChannelView{}, err
	}
	id, ok := dms[others[0]]
	if !ok {
		id = uuid.NewV7()
		dms[others[0]] = id
	}
	return chat.ChannelView{ID: id, Kind: chat.KindDirect}, nil
}

func newCopy(store *workflowstest.Store, src *sources) *copies.Service {
	return copies.NewService(copies.Ports{
		Store: store, Webhooks: src, Rules: rulesOf{src}, Accounts: src, Directs: src, Now: func() time.Time { return now },
	})
}

func ids(n int) []uuid.UUID {
	out := make([]uuid.UUID, n)
	for i := range out {
		out[i] = uuid.NewV7()
	}
	return out
}

// Every kind becomes a workflow of its id that the catalog accepts as
// ADR 0037's table says, owned as its source was and paused as it
// paused, and its source is marked copied; an integration's account is
// its workflow's, and adopted.
func TestEveryKindBecomesItsWorkflow(t *testing.T) {
	id := ids(12)
	channel, owner, account, agentID, person := id[0], id[1], id[2], id[3], id[4]
	src := &sources{
		hooks: []integrations.Integration{
			{ID: id[5], Kind: integrations.KindIncoming, Name: "Alerts", ChannelID: channel, AccountID: account,
				URL: "https://ops.example.org/answers", CreatedBy: owner},
			{ID: id[6], Kind: integrations.KindOutgoing, Name: "CI", ChannelID: channel, AccountID: account, URL: "https://ci.example.org/hook",
				TriggerWords: []string{"deploy", "c++"}, CreatedBy: owner, PausedAt: &now},
		},
		rules: []module.CopiedRule{
			{ID: id[7], ChannelID: channel, AgentID: agentID, CreatedBy: owner, Name: "Triage", Kind: "message", Words: []string{"bug"},
				Pattern: "^err", SenderID: person, Instruction: "Triage it."},
			{ID: id[8], ChannelID: channel, AgentID: agentID, CreatedBy: owner, Name: "Files", Kind: "file", Instruction: "Sum it up."},
			{ID: id[9], ChannelID: channel, AgentID: agentID, CreatedBy: owner, Name: "Welcome", Kind: "member", Instruction: "Greet.", Paused: true},
			{ID: id[10], ChannelID: channel, AgentID: agentID, Name: "Chase", Kind: "actionItem", AfterMinutes: 60},
		},
		tasks: []module.CopiedTask{{ID: id[11], AgentID: agentID, UserID: person, Instruction: "Plan my week\nin detail",
			Repeat: "weekly", TimeZone: "Europe/Vienna", RunAt: time.Date(2026, 12, 21, 7, 30, 0, 0, time.UTC)}},
	}
	store := &workflowstest.Store{}
	n, err := newCopy(store, src).Copy(t.Context())
	// Seven copied, and the rule of an erased creator, copied paused, pauses
	// its source.
	if err != nil || n != 8 || len(src.retired) != 1 || src.retired[id[10]] {
		t.Fatalf("copied %d, retired %v: %v", n, src.retired, err)
	}
	want := map[uuid.UUID]struct {
		trigger string
		enabled bool
		owner   uuid.UUID
	}{
		id[5]: {"webhook", true, owner}, id[6]: {"message", false, owner}, id[7]: {"message", true, owner}, id[8]: {"message", true, owner},
		id[9]: {"member", false, owner}, id[10]: {"recordChanged", false, uuid.UUID{}}, id[11]: {"schedule", true, person},
	}
	for source, w := range want {
		got, err := store.Workflow(t.Context(), source)
		if err != nil {
			t.Fatalf("%s: %v", source, err)
		}
		checked := definition.Check(got.Definition)
		if len(checked.Problems) != 0 || got.Personal() && len(checked.Unplaced) != 0 {
			t.Errorf("%s: %s: %+v %v", got.Name, got.Definition, checked.Problems, checked.Unplaced)
		}
		if definition.TriggerKindOf(got.Definition) != w.trigger || got.Enabled != w.enabled || got.OwnerID != w.owner {
			t.Errorf("%s: %+v", got.Name, got)
		}
		if !slices.Contains(src.copied, source) {
			t.Errorf("%s not marked copied", got.Name)
		}
	}
	hook, err := store.Workflow(t.Context(), id[6])
	if err != nil || hook.AccountID != account || hook.ChannelID != channel || hook.PausedReason != workflows.ErrorOwnerLost {
		t.Errorf("the outgoing webhook's workflow: %+v %v", hook, err)
	}
	if !slices.Equal(src.adopted, []uuid.UUID{account, account}) {
		t.Errorf("adopted %v", src.adopted)
	}
	checkTask(t, store, id[11], dms[agentID])
}

// checkTask: a weekly task at 07:30 UTC on a Monday runs Mondays at 08:30
// in Vienna, in the direct conversation dm, named by its first line.
func checkTask(t *testing.T, store *workflowstest.Store, id, dm uuid.UUID) {
	t.Helper()
	task, err := store.Workflow(t.Context(), id)
	var def struct {
		Trigger struct {
			Times    []string `json:"times"`
			Weekdays []string `json:"weekdays"`
		} `json:"trigger"`
		Steps []struct {
			Place string `json:"place"`
		} `json:"steps"`
	}
	if err == nil {
		err = json.Unmarshal(task.Definition, &def)
	}
	if err != nil || !task.Personal() || task.Name != "Plan my week" || !slices.Equal(def.Trigger.Times, []string{"08:30"}) ||
		!slices.Equal(def.Trigger.Weekdays, []string{"mon"}) || def.Steps[0].Place != dm.String() {
		t.Errorf("the task's workflow: %+v %s %v", task, task.Definition, err)
	}
}

// A copy that runs again, or after one that stopped before it marked its
// source, adds nothing and marks what is left; a name taken in the
// channel gets the first number free.
func TestACopyRunsAgainAndTakesAFreeName(t *testing.T) {
	id := ids(4)
	channel, owner := id[0], id[1]
	hook := integrations.Integration{ID: id[2], Kind: integrations.KindIncoming, Name: "Alerts", ChannelID: channel, AccountID: id[3], CreatedBy: owner}
	store := &workflowstest.Store{}
	taken := workflows.Workflow{ID: uuid.NewV7(), Scope: workflows.ScopeChannel, ChannelID: channel, OwnerID: owner, Name: "Alerts", Version: 1,
		Definition: []byte(`{"trigger":{"kind":"member"},"steps":[{"id":"a","kind":"wait","minutes":1}]}`), CreatedAt: now}
	if err := store.Insert(t.Context(), taken, 50, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	src := &sources{hooks: []integrations.Integration{hook}}
	c := newCopy(store, src)
	if _, err := c.Copy(t.Context()); err != nil {
		t.Fatal(err)
	}
	src.copied = nil // as if it stopped before it marked the webhook
	n, err := c.Copy(t.Context())
	if err != nil || n != 1 || !slices.Equal(src.copied, []uuid.UUID{hook.ID}) {
		t.Fatalf("again: %d %v %v", n, src.copied, err)
	}
	list, err := store.Workflows(t.Context(), channel)
	if err != nil || len(list) != 2 {
		t.Fatalf("workflows %+v %v", list, err)
	}
	got, err := store.Workflow(t.Context(), hook.ID)
	if err != nil || got.Name != "Alerts (2)" {
		t.Errorf("copy %+v %v", got, err)
	}
	n, err = c.Copy(t.Context())
	if err != nil || n != 0 {
		t.Errorf("a third run copied %d: %v", n, err)
	}
}

// A recurring task of a person who may no longer sign in is copied
// paused, as it ran no more for them.
func TestATaskOfAPersonGoneIsCopiedPaused(t *testing.T) {
	id := ids(3)
	src := &sources{gone: id[1], tasks: []module.CopiedTask{{ID: id[0], AgentID: id[2], UserID: id[1], Instruction: "Report", Repeat: "daily", RunAt: now}}}
	store := &workflowstest.Store{}
	if _, err := newCopy(store, src).Copy(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, err := store.Workflow(t.Context(), id[0])
	if err != nil || got.Enabled || got.PausedReason != workflows.ErrorOwnerLost || !slices.Contains(src.copied, id[0]) {
		t.Errorf("%+v %v", got, err)
	}
}

var errInterrupted = errors.New("interrupted")

func (s *sources) ActiveCopies(_ context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for _, id := range s.copied {
		if _, gone := s.retired[id]; !gone && !s.paused(id) && after.Compare(id) < 0 {
			out = append(out, id)
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return out[:min(limit, len(out))], nil
}

// paused is a source paused at the release before, which fires nothing.
func (s *sources) paused(id uuid.UUID) bool {
	return slices.ContainsFunc(s.hooks, func(i integrations.Integration) bool { return i.ID == id && i.PausedAt != nil }) ||
		slices.ContainsFunc(s.rules, func(r module.CopiedRule) bool { return r.ID == id && r.Paused })
}

func (s *sources) RetireCopy(ctx context.Context, id uuid.UUID, deleted bool) error {
	// A source is retired by its id, marked copied or not, and marked so.
	if err := s.mark(id); err != nil {
		return err
	}
	if s.retired == nil {
		s.retired = map[uuid.UUID]bool{}
	}
	s.retired[id] = s.retired[id] || deleted
	// A task has no pause: it goes, as in the assistant's store.
	s.tasks = slices.DeleteFunc(s.tasks, func(t module.CopiedTask) bool { return t.ID == id })
	return nil
}

// A recurring task an agent set without the person's yes, or one a key or
// a channel bounded, is copied paused for them to check: as a workflow
// it would act on their full access.
func TestABoundedTaskIsCopiedForReview(t *testing.T) {
	id := ids(3)
	src := &sources{tasks: []module.CopiedTask{{ID: id[0], AgentID: id[2], UserID: id[1], Instruction: "Report", Repeat: "daily", RunAt: now, Bounded: true}}}
	store := &workflowstest.Store{}
	if _, err := newCopy(store, src).Copy(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, err := store.Workflow(t.Context(), id[0])
	if err != nil || got.Enabled || got.PausedReason != workflows.ErrorReview {
		t.Errorf("%+v %v", got, err)
	}
	// Its person hears of it, and it waits in their Waiting for you list.
	notices := store.Notices()
	if len(notices) != 1 || notices[0].Recipients[0].UserID != id[1] || notices[0].Recipients[0].Source != workflows.SourceWorkflowPaused {
		t.Errorf("notices %+v", notices)
	}
	waits, err := store.Reviewing(t.Context(), id[1], time.Time{}, uuid.UUID{}, 10)
	if err != nil || len(waits) != 1 || waits[0].WorkflowID != id[0] {
		t.Errorf("waits %+v %v", waits, err)
	}
}

// A registered command becomes a workspace workflow whose command works
// in every channel, as it did, posting as its account, its calls
// confirmed by the upgrade, as it ran before; it runs at once.
func TestACommandBecomesAWorkspaceWorkflowEverywhere(t *testing.T) {
	store := &workflowstest.Store{}
	admin, account, id := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	src := &sources{hooks: []integrations.Integration{{
		ID: id, Kind: integrations.KindCommand, Name: "deploy", Description: "Deploy a branch", AccountID: account,
		URL: "https://ci.example.org/deploy", Visibility: module.SlashPrivate, CreatedBy: admin, Privileged: true, ArgumentHint: "[branch]",
	}}}
	if _, err := newCopy(store, src).Copy(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, err := store.Workflow(t.Context(), id)
	if err != nil || !got.Workspace() || !got.Enabled || got.AccountID != account || got.OwnerID != (uuid.UUID{}) || got.Name != "Deploy a branch" {
		t.Fatalf("the command's workflow: %+v %v", got, err)
	}
	checked := definition.Check(got.Definition)
	on, visibility := definition.EverywhereOf(got.Definition)
	if len(checked.Problems) != 0 || !on || visibility != "private" || definition.CommandOf(got.Definition) != "deploy" ||
		definition.ArgumentHintOf(got.Definition) != "[branch]" {
		t.Errorf("definition %s: %+v", got.Definition, checked.Problems)
	}
	by, err := store.ConfirmedBy(t.Context(), id, 1)
	if err != nil || !slices.Equal(by, []uuid.UUID{workflows.ByUpgrade}) || !slices.Contains(src.copied, id) || !slices.Equal(src.adopted, []uuid.UUID{account}) {
		t.Errorf("confirmed by %v, copied %v, adopted %v: %v", by, src.copied, src.adopted, err)
	}
}

// MarkCopiedAsRead marks a webhook only as it is now in hooks.
func (s *sources) MarkCopiedAsRead(_ context.Context, read integrations.Integration) error {
	s.edit()
	i := slices.IndexFunc(s.hooks, func(h integrations.Integration) bool { return h.ID == read.ID })
	if i < 0 {
		return fmt.Errorf("%w: %s", integrations.ErrNotFound, read.ID)
	}
	if i >= 0 && (s.hooks[i].URL != read.URL || s.hooks[i].CreatedBy != read.CreatedBy || (s.hooks[i].PausedAt == nil) != (read.PausedAt == nil)) {
		return integrations.ErrConflict
	}
	return s.mark(read.ID)
}

// MarkCopied marks a rule or task only as it is now (Read).
func (s *sources) MarkCopied(_ context.Context, id uuid.UUID, read string) (bool, error) {
	s.edit()
	if !slices.ContainsFunc(s.rules, func(r module.CopiedRule) bool { return r.ID == id }) &&
		!slices.ContainsFunc(s.tasks, func(t module.CopiedTask) bool { return t.ID == id }) {
		return false, module.ErrCopySourceGone
	}
	for _, r := range s.rules {
		if r.ID == id && r.Read != read {
			return false, nil
		}
	}
	for _, t := range s.tasks {
		if t.ID == id && t.Read != read {
			return false, nil
		}
	}
	return true, s.mark(id)
}

func (s *sources) ResumeCopy(_ context.Context, id, by uuid.UUID) error {
	s.resumed = append(s.resumed, id)
	s.resumedBy = append(s.resumedBy, by)
	return nil
}

// rulesOf is the sources as module.Copies, whose ResumeCopy has no person.
type rulesOf struct{ *sources }

func (r rulesOf) ResumeCopy(_ context.Context, id uuid.UUID) error {
	r.resumed = append(r.resumed, id)
	return nil
}

// edit runs onMark once, as a person who edits the source while it is
// copied.
func (s *sources) edit() {
	if f := s.onMark; f != nil {
		s.onMark = nil
		f()
	}
}

func (s *sources) CopySourceThere(_ context.Context, id uuid.UUID) (bool, error) {
	return slices.ContainsFunc(s.hooks, func(h integrations.Integration) bool { return h.ID == id }), nil
}

func (r rulesOf) CopySourceThere(_ context.Context, id uuid.UUID, withTasks bool) (bool, error) {
	return slices.ContainsFunc(r.rules, func(c module.CopiedRule) bool { return c.ID == id }) ||
		withTasks && slices.ContainsFunc(r.tasks, func(t module.CopiedTask) bool { return t.ID == id }), nil
}
