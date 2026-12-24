// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents_test

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/documentstest"
)

// tickets is a kind of live block a module could bring.
func tickets() []module.OfferedLiveBlock {
	return []module.OfferedLiveBlock{{
		Kind: "tickets", Operation: "listTickets", Description: "Open tickets.",
		Params: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"queue"},
			"properties": map[string]any{"queue": map[string]any{"type": "string", "format": "uuid"}, "limit": map[string]any{"type": "integer", "maximum": 50}},
		},
	}}
}

func withLive(params string) documents.NewCommit {
	step := fmt.Sprintf(`[{"stepType":"replace","from":0,"to":0,"slice":{"content":[{"type":"liveBlock","attrs":{"kind":"tickets","params":%s}}]}}]`, params)
	return documents.NewCommit{Ref: uuid.NewV7(), Schema: documents.SchemaVersion, Steps: jsontext.Value(step)}
}

// A document takes a live block as its module's schema says, also while the
// module is switched off, and names its operation in Markdown.
func TestADocumentHoldsLiveBlocksOfTheKindsModulesBring(t *testing.T) {
	h := documentstest.NewHarness(t, documents.WithLiveBlocks(documents.NewLiveBlocks(tickets)))
	ada, _ := h.Member()
	d := h.Document(ada, h.Channel(ada, "plans", chat.KindPrivate).ID, "Plan")
	const queue = "00000000-0000-7000-8000-000000000001"
	for name, c := range map[string]struct{ params, says string }{
		"a missing parameter": {`{}`, "queue"},
		"another's parameter": {`{"queue":"` + queue + `","rows":[1]}`, "rows"},
		"no id":               {`{"queue":"x"}`, "queue"},
		"past a bound":        {`{"queue":"` + queue + `","limit":51}`, "limit"},
	} {
		_, err := h.Service.Send(ada, d.ID, withLive(c.params))
		if !errors.Is(err, documents.ErrInvalidInput) || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", name, err)
		}
	}
	h.Send(ada, d.ID, withLive(`{"queue":"`+queue+`","limit":5}`))
	got, err := h.Service.Get(ada, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if text := h.Service.Markdown(got.Tree); text != "[listTickets](<aiyori:live/tickets?limit=5&queue="+queue+">)" {
		t.Errorf("reads %q", text)
	}
}

// Without a module that brings some, a document holds no live block.
func TestADocumentHoldsNoUnknownLiveBlock(t *testing.T) {
	h := documentstest.NewHarness(t)
	ada, _ := h.Member()
	d := h.Document(ada, h.Channel(ada, "plans", chat.KindPrivate).ID, "Plan")
	if _, err := h.Service.Send(ada, d.ID, withLive(`{}`)); !errors.Is(err, documents.ErrInvalidInput) {
		t.Errorf("got %v, want refused", err)
	}
}

// A document holds a kind's own number of blocks at most, and
// MaxLiveBlocks of all.
func TestADocumentHoldsSoManyLiveBlocks(t *testing.T) {
	few := tickets()[0]
	few.Kind, few.Most = "few", 3
	h := documentstest.NewHarness(t, documents.WithLiveBlocks(documents.NewLiveBlocks(func() []module.OfferedLiveBlock {
		return append(tickets(), few)
	})))
	all := h.Service.LiveBlocks()
	if all[0].Most != documents.MaxLiveBlocks || all[1].Most != 3 {
		t.Errorf("offered with %d and %d at most", all[0].Most, all[1].Most)
	}
	ada, _ := h.Member()
	channel := h.Channel(ada, "plans", chat.KindPrivate).ID
	for kind, most := range map[string]int{"tickets": documents.MaxLiveBlocks, "few": 3} {
		d := h.Document(ada, channel, kind)
		block := fmt.Sprintf(`{"type":"liveBlock","attrs":{"kind":%q,"params":{"queue":"00000000-0000-7000-8000-000000000001"}}}`, kind)
		with := func(version, n int) documents.NewCommit {
			step := `[{"stepType":"replace","from":0,"to":0,"slice":{"content":[` + strings.TrimSuffix(strings.Repeat(block+",", n), ",") + `]}}]`
			return documents.NewCommit{Version: version, Ref: uuid.NewV7(), Schema: documents.SchemaVersion, Steps: jsontext.Value(step)}
		}
		h.Send(ada, d.ID, with(0, most))
		if _, err := h.Service.Send(ada, d.ID, with(1, 1)); !errors.Is(err, documents.ErrInvalidInput) || !strings.Contains(err.Error(), fmt.Sprint(most)) {
			t.Errorf("one more than %d of %s: %v", most, kind, err)
		}
	}
}
