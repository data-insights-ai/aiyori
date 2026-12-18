// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workspace_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/labels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/workspace"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

// labelSet is chat's labels: one label, on the channels in on.
type labelSet struct {
	label uuid.UUID
	on    []uuid.UUID
}

func (l labelSet) Label(_ context.Context, id uuid.UUID) (labels.Label, error) {
	if id != l.label {
		return labels.Label{}, chat.ErrNotFound
	}
	return labels.Label{ID: id, Name: "customer"}, nil
}

func (l labelSet) OfChannel(_ context.Context, channelID uuid.UUID) ([]labels.Label, error) {
	if !slices.Contains(l.on, channelID) {
		return nil, nil
	}
	return []labels.Label{{ID: l.label, Name: "customer"}}, nil
}

func (l labelSet) Places(context.Context, uuid.UUID) ([]uuid.UUID, error) { return l.on, nil }

// accounts makes the workflow's account, or fails with err.
type accounts struct {
	made uuid.UUID
	err  error
}

func (a accounts) CreateWorkflowAccount(context.Context, string) (identity.User, error) {
	return identity.User{ID: a.made}, a.err
}

type world struct {
	store       *workflowstest.Store
	labels      labelSet
	part        *workspace.Part
	one, sealed uuid.UUID
	account     uuid.UUID
}

func newWorld(err error) world {
	w := world{store: &workflowstest.Store{}, one: uuid.NewV7(), sealed: uuid.NewV7(), account: uuid.NewV7()}
	w.labels = labelSet{label: uuid.NewV7(), on: []uuid.UUID{w.one, w.sealed}}
	w.part = workspace.New(workspace.Ports{Store: w.store, Labels: w.labels, Accounts: accounts{made: w.account, err: err}})
	return w
}

func (w world) workflow() workflows.Workflow {
	at := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	return workflows.Workflow{
		ID: uuid.NewV7(), Scope: workflows.ScopeWorkspace, LabelID: w.labels.label, WrittenBy: uuid.NewV7(), Name: "Report",
		Enabled: true, Version: 1, Definition: []byte(`{"trigger":{"kind":"member"},"steps":[{"id":"a","kind":"wait","minutes":1}]}`),
		CreatedAt: at, UpdatedAt: at,
	}
}

// A workspace workflow names a label of the workspace and no place of its
// own; the channel each run belongs to pays its assistant steps.
func TestAWorkspaceWorkflowNamesALabelAndNoPlace(t *testing.T) {
	w := newWorld(nil)
	place := uuid.NewV7()
	def := `{"trigger":{"kind":"member"},"steps":[{"id":"say","kind":"post","text":"Hi","place":"` + place.String() + `"},` +
		`{"id":"sum","kind":"assistant","assistantId":"` + uuid.NewV7().String() + `","instruction":"Sum up."}]}`
	checked := definition.Check([]byte(def))
	r := workflows.Request{Scope: workflows.ScopeWorkspace, ChannelID: w.one, LabelID: uuid.NewV7(), Definition: []byte(def)}
	problems, payers, err := w.part.Check(t.Context(), r, checked)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, p := range problems {
		paths = append(paths, p.Path+" "+string(p.Code))
	}
	want := []string{"/channelId scopeField", "/labelId label", "/definition/steps/0/place workspacePlace"}
	if !slices.Equal(paths, want) {
		t.Errorf("problems %v; want %v", paths, want)
	}
	if len(payers) != 1 || payers[0].StepID != "sum" || payers[0].LabelID != r.LabelID || payers[0].ChannelID != (uuid.UUID{}) {
		t.Errorf("payers %+v", payers)
	}
}

// A channel's labels bring the workflows of those labels; an encrypted
// or direct conversation brings none, whatever its labels.
func TestAChannelsLabelsBringItsWorkspaceWorkflows(t *testing.T) {
	w := newWorld(nil)
	wf, err := w.part.Insert(t.Context(), w.workflow(), 50)
	if err != nil {
		t.Fatal(err)
	}
	if wf.AccountID != w.account {
		t.Errorf("its account: %v", wf.AccountID)
	}
	for _, c := range []struct {
		name string
		view chat.ChannelView
		want int
	}{
		{"labeled", chat.ChannelView{ID: w.one, Kind: chat.KindPublic}, 1},
		{"encrypted", chat.ChannelView{ID: w.sealed, Kind: chat.KindPrivate, Encrypted: true}, 0},
		{"archived", chat.ChannelView{ID: w.one, Kind: chat.KindPublic, ArchivedAt: new(time.Now())}, 0},
		{"unlabeled", chat.ChannelView{ID: uuid.NewV7(), Kind: chat.KindPublic}, 0},
	} {
		got, err := w.part.Brought(t.Context(), c.view)
		if err != nil || len(got) != c.want {
			t.Errorf("%s: %+v %v", c.name, got, err)
		}
	}
}

// The workflow's change reaches every channel its label is on.
func TestAWorkspaceWorkflowsEventReachesEveryLabeledChannel(t *testing.T) {
	w := newWorld(nil)
	ev, err := w.part.EventOf(t.Context(), w.workflow())
	if err != nil || ev.ChannelID != (uuid.UUID{}) || !slices.Equal(ev.Labeled, w.labels.on) {
		t.Errorf("event %+v %v", ev, err)
	}
}

// An account made for a workflow that could not be stored goes to
// retirement; a failure to make it stores nothing.
func TestAnInsertThatFailsStoresNoWorkflow(t *testing.T) {
	refused := errors.New("identity is down")
	w := newWorld(refused)
	_, err := w.part.Insert(t.Context(), w.workflow(), 50)
	if !errors.Is(err, refused) {
		t.Errorf("err %v", err)
	}
	all, err := w.store.All(t.Context(), uuid.UUID{}, 10)
	if err != nil || len(all) != 0 {
		t.Errorf("stored %+v %v", all, err)
	}
}
