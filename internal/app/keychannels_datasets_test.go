// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"encoding/json/v2"
	"maps"
	"net/http"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// withDataSets creates a data set of the other channel and adds its id and
// the bodies of the data sets' operations to the walk's, so a key limited
// to its channel neither reads nor fills the other's data sets.
func (w *keyWorld) withDataSets(t *testing.T, ids, bodies map[string]string) {
	t.Helper()
	const request = `{"name":"Open tickets","columns":[{"name":"open","type":"number"}]}`
	rec := w.callWith(t, w.fullKey(t), http.MethodPost, "/channels/"+w.other.String()+"/data-sets", request)
	var created api.DataSet
	if err := json.Unmarshal(rec.Body.Bytes(), &created); rec.Code != http.StatusCreated || err != nil {
		t.Fatalf("create a data set: %d %s, %v", rec.Code, rec.Body, err)
	}
	ids["{dataSetId}"] = uuid.UUID(created.Id).String()
	maps.Copy(bodies, map[string]string{
		"CreateDataSet": request, "UpdateDataSet": `{"version":1,"name":"Tickets"}`, "WriteDataSetRows": `{"rows":[{"open":1}]}`,
		"AgreeToDataSetSource": `{"tool":"calendar_events","arguments":{}}`, "AgreeToDataSetReaders": `{"version":1}`,
	})
}
