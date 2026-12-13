// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"encoding/json/v2"
	"maps"
	"net/http"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// withMemory proposes an entry from the other channel's message and adds
// its id and the bodies of the record's operations to the walk's, so a
// key limited to its channel neither reads nor keeps the other's record.
func (w *keyWorld) withMemory(t *testing.T, ids, bodies map[string]string) {
	t.Helper()
	rec := w.callWith(t, w.fullKey(t), http.MethodPost, "/channels/"+w.other.String()+"/entries",
		`{"entries":[{"kind":"decision","text":"Ship on Friday","messageId":"`+w.message.String()+`"}]}`)
	var entries api.ChannelEntryList
	if err := json.Unmarshal(rec.Body.Bytes(), &entries); rec.Code != http.StatusCreated || err != nil || len(entries.Items) != 1 {
		t.Fatalf("propose: %d %s, %v", rec.Code, rec.Body, err)
	}
	ids["{entryId}"] = uuid.UUID(entries.Items[0].Id).String()
	due := `"` + time.Now().Add(time.Hour).Format(time.RFC3339) + `"`
	maps.Copy(bodies, map[string]string{
		"ProposeChannelEntries": `{"entries":[{"kind":"actionItem","text":"x","messageId":"` + w.message.String() + `","dueAt":` + due + `}]}`,
		"UpdateChannelEntry":    `{"text":"x"}`,
		"ConfirmChannelEntry":   `{"text":"x"}`,
	})
}
