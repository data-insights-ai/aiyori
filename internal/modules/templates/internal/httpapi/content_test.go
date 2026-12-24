// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
)

// sets and papers let every part be created.
type (
	sets   struct{ applying.DataSets }
	papers struct{ applying.Documents }
)

func (sets) Check(context.Context, uuid.UUID, datasets.New) error { return nil }

func (papers) CheckDocument(context.Context, documents.NewDocument) error { return nil }

// The dashboard's preview answers as the contract has it, with who reads
// the data set and the workflow turned off.
func TestADashboardsPreviewAnswersAsTheContractSays(t *testing.T) {
	body := standupBody()
	body.TemplateId = "dashboard"
	body.Values = map[string]any{"channel": uuid.NewV7().String(), "title": "Shop", "figure": "Orders", "about": "Per day."}
	preview, err := handlers(t).PreviewAgentTemplate(member(), api.PreviewAgentTemplateRequestObject{Body: &body})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, preview)
	p := preview.(api.PreviewAgentTemplate200JSONResponse)
	if !p.Applicable || len(p.Parts) != 5 {
		t.Fatalf("preview %+v", p)
	}
	if d := p.Parts[2].DataSet; d == nil || d.Audience != api.DataSetAudienceChannel || *d.KeyColumn != "time" || p.Parts[2].ChannelId == nil {
		t.Errorf("the data set %+v", d)
	}
	if w := p.Parts[3].Workflow; w == nil || w.Enabled || w.Scope != api.AgentTemplatePreviewWorkflowScopeChannel {
		t.Errorf("the workflow %+v", w)
	}
	if d := p.Parts[4].Document; d == nil || !d.Writes || *d.Title != "Shop" || d.Section != nil {
		t.Errorf("the document %+v", d)
	}
}
