// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"encoding/json/v2"
	"strings"
	"testing"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets/datasetstest"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/notify/waiting"
)

// The browser and the API get a restricted data set without its name, its
// columns, its size or when it was written.
func TestARestrictedDataSetIsAnsweredWithoutWhatItHolds(t *testing.T) {
	h := datasetstest.NewHarness(t)
	ada, adaID := h.Member()
	eve, eveID := h.Member()
	channel := h.Channel(ada, "figures", chat.KindPrivate).ID
	h.Joined(ada, channel, eveID)
	d := h.DataSet(ada, channel, datasetstest.Tickets(datasets.Settings{Audience: datasets.AudienceChosen, People: []uuid.UUID{adaID}}))
	h.Write(ada, d.ID, map[string]any{"open": 41.0, "note": "secret"})
	handlers := httpapi.NewHandlers(h.Service)
	got, err := handlers.GetDataSet(eve, api.GetDataSetRequestObject{DataSetId: types.UUID(d.ID)})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, got)
	b, err := json.Marshal(got, json.Deterministic(true))
	want := `{"canManage":false,"channelId":"` + channel.String() + `","id":"` + d.ID.String() + `","state":"restricted","version":1}`
	if err != nil || string(b) != want {
		t.Errorf("eve gets %s %v, want %s", b, err, want)
	}
	workflow := uuid.NewV7()
	if err := h.Service.Connect(ada, workflow, []uuid.UUID{d.ID}); err != nil {
		t.Fatal(err)
	}
	got, err = handlers.GetDataSet(ada, api.GetDataSetRequestObject{DataSetId: types.UUID(d.ID)})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, got)
	b, err = json.Marshal(got, json.Deterministic(true))
	filler := `"attached":true,"ownerId":"` + adaID.String() + `"`
	if err != nil || !strings.Contains(string(b), `"name":"Open tickets"`) || !strings.Contains(string(b), `"rowCount":1`) ||
		!strings.Contains(string(b), filler) {
		t.Errorf("ada gets %s %v", b, err)
	}
	rows, err := handlers.ListDataSetRows(ada, api.ListDataSetRowsRequestObject{DataSetId: types.UUID(d.ID)})
	apitest.Answer(t, rows)
	page, ok := rows.(api.ListDataSetRows200JSONResponse)
	if err != nil || !ok || len(page.Items) != 1 || page.Items[0].Cells["open"] != 41.0 || *page.Items[0].WrittenBy != types.UUID(adaID) {
		t.Errorf("ada's rows %+v %v", rows, err)
	}
}

// A first write that waits is a proposal of the kind dataSetWrite, which a
// person accepts.
func TestAFirstWriteIsAProposal(t *testing.T) {
	h := datasetstest.NewHarness(t)
	ada, adaID := h.Member()
	channel, flow := h.Channel(ada, "figures", chat.KindPrivate).ID, uuid.NewV7()
	d := h.DataSet(ada, channel, datasetstest.Tickets(datasets.Settings{}))
	if err := h.Service.Connect(ada, flow, []uuid.UUID{d.ID}); err != nil {
		t.Fatal(err)
	}
	in := datasets.Fill{DataSetID: d.ID, WorkflowID: flow, EffectID: uuid.NewV7(), Rows: []map[string]any{{"open": 1.0}}, Propose: true}
	if out, err := h.Service.Fill(ada, in); err != nil || !out.Waits {
		t.Fatalf("filled %+v %v", out, err)
	}
	p := httpapi.NewProposals(h.Service)
	list, err := p.Waiting(ada, waiting.Listing{ChannelID: channel, Limit: 5})
	if err != nil || len(list) != 1 || list[0].Kind != waiting.KindDataSetWrite || list[0].ProposedBy != adaID || list[0].ID != in.EffectID {
		t.Fatalf("waiting %+v %v", list, err)
	}
	shown, ok := list[0].Details.(api.DataSetWriteProposal)
	if !ok || shown.RowCount != 1 || len(shown.Rows) != 1 || shown.Rows[0]["open"] != 1.0 {
		t.Errorf("shows %+v", list[0].Details)
	}
	if _, err := p.Accept(ada, list[0], nil); err != nil {
		t.Fatal(err)
	}
	if _, found, err := p.Proposal(ada, in.EffectID); found || err != nil {
		t.Errorf("still there: %v %v", found, err)
	}
}
