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

// withDocuments creates a document of the other channel and adds its id
// and the bodies of the documents' operations to the walk's, so a key
// limited to its channel neither reads nor writes the other's documents.
func (w *keyWorld) withDocuments(t *testing.T, ids, bodies map[string]string) {
	t.Helper()
	const request = `{"title":"Plan"}`
	rec := w.callWith(t, w.fullKey(t), http.MethodPost, "/channels/"+w.other.String()+"/documents", request)
	var created api.DocumentWithText
	if err := json.Unmarshal(rec.Body.Bytes(), &created); rec.Code != http.StatusCreated || err != nil {
		t.Fatalf("create a document: %d %s, %v", rec.Code, rec.Body, err)
	}
	id := uuid.UUID(created.Id).String()
	ids["{documentId}"] = id
	sealed := `"ref":"` + uuid.NewV7().String() + `","schema":2,"epoch":1}`
	maps.Copy(bodies, map[string]string{
		"CreateDocument": request, "UpdateDocument": request,
		"EditDocumentBlocks":      `{"edits":[{"op":"append","markdown":"x"}]}`,
		"SetChannelDocument":      `{"documentId":"` + id + `"}`,
		"ShowDocumentCaret":       `{"version":0}`,
		"CommentOnDocument":       `{"version":0,"markdown":"hi","range":{"from":1,"to":2}}`,
		"SendSealedDocumentEntry": `{"kind":"commit","version":1,"sealed":"x",` + sealed,
		"CreateSealedDocument": `{"documentId":"` + uuid.NewV7().String() + `","messageId":"` + uuid.NewV7().String() +
			`","ciphertext":"YWJj","snapshot":"x",` + sealed,
		"SendDocumentCommit": `{"version":0,"ref":"` + uuid.NewV7().String() + `","schema":1,` +
			`"steps":[{"stepType":"replace","from":1,"to":1,"slice":{"content":[{"type":"text","text":"x"}]}}]}`,
	})
}
