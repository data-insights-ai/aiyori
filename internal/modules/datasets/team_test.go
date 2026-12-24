// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasets_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets/datasetstest"
)

// team is a private channel of ada, who owns it, ben and eve, with zoe
// outside.
type team struct {
	*datasetstest.Harness
	ada, ben, eve, zoe         context.Context
	adaID, benID, eveID, zoeID uuid.UUID
	channel                    uuid.UUID
}

func newTeam(t *testing.T, opts ...datasets.Option) team {
	t.Helper()
	h := datasetstest.NewHarness(t, opts...)
	f := team{Harness: h}
	f.ada, f.adaID = h.Member()
	f.ben, f.benID = h.Member()
	f.eve, f.eveID = h.Member()
	f.zoe, f.zoeID = h.Member()
	f.channel = h.Channel(f.ada, "figures", chat.KindPrivate).ID
	h.Joined(f.ada, f.channel, f.benID)
	h.Joined(f.ada, f.channel, f.eveID)
	return f
}

// chosen are settings under which these people alone read.
func chosen(people ...uuid.UUID) datasets.Settings {
	return datasets.Settings{Audience: datasets.AudienceChosen, People: people}
}

// flow is a workflow of the person in ctx that fills the data set.
func (f team) flow(ctx context.Context, owner, id uuid.UUID) uuid.UUID {
	f.T.Helper()
	w := uuid.NewV7()
	f.Owners[w] = owner
	if err := f.Service.Connect(ctx, w, []uuid.UUID{id}); err != nil {
		f.T.Fatalf("connect: %v", err)
	}
	return w
}

func fill(id, workflow uuid.UUID, open any) datasets.Fill {
	return datasets.Fill{DataSetID: id, WorkflowID: workflow, EffectID: uuid.NewV7(), Rows: []map[string]any{{"open": open}}}
}

// get is the data set as ctx sees it.
func (f team) get(ctx context.Context, id uuid.UUID) datasets.View {
	f.T.Helper()
	v, err := f.Service.Get(ctx, id)
	if err != nil {
		f.T.Fatalf("get: %v", err)
	}
	return v
}

// widen shows the data set to everyone in the channel, as ctx.
func (f team) widen(ctx context.Context, id uuid.UUID) {
	f.T.Helper()
	all := datasets.AudienceChannel
	if _, err := f.Service.Update(ctx, id, datasets.Change{Version: f.get(ctx, id).Version, Audience: &all}); err != nil {
		f.T.Fatalf("widen: %v", err)
	}
}

// An encrypted channel has no data sets: none is created, and one that was
// there takes no row from a person or a workflow.
func TestAnEncryptedChannelTakesNoDataSet(t *testing.T) {
	f := newTeam(t)
	in := datasetstest.Tickets(datasets.Settings{})
	d := f.DataSet(f.ada, f.channel, in)
	w := f.flow(f.ada, f.adaID, d.ID)
	f.Stack.Store.SetEncrypted(f.channel)
	_, created := f.Service.Create(f.ada, f.channel, in)
	_, written := f.Service.Write(f.ada, d.ID, []map[string]any{{"open": 1.0}})
	_, filled := f.Service.Fill(f.ada, fill(d.ID, w, 1.0))
	for name, err := range map[string]error{
		"created": created, "checked": f.Service.Check(f.ada, f.channel, in), "written": written, "filled": filled,
		"a workflow saved on it": f.Service.CheckFill(f.ada, d.ID, []string{"open"}),
	} {
		if !errors.Is(err, datasets.ErrConflict) || !strings.Contains(err.Error(), "end-to-end encrypted") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
