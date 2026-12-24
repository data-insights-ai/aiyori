// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package templatestest

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets/datasetstest"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/documentstest"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
)

// Owners are the parts' owners for a test that checks definitions: the
// real services of data sets and documents, whose texts hold the live
// block of a data set, with the test's workflows and skill format.
func Owners(t *testing.T, w templates.Workflows, s templates.Skills) templates.Owners {
	t.Helper()
	live := documents.WithLiveBlocks(documents.NewLiveBlocks(func() []module.OfferedLiveBlock {
		b := datasets.LiveBlock()
		return []module.OfferedLiveBlock{{On: true, Kind: b.Kind, Operation: b.Operation, Description: b.Description, Params: b.Params}}
	}))
	return templates.Owners{
		Workflows: w, Skills: s, DataSets: datasetstest.NewHarness(t).Service, Documents: documentstest.NewHarness(t, live).Service,
	}
}
