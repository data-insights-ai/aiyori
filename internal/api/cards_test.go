// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package api_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
)

func TestCardsMapByTheirJSON(t *testing.T) {
	if api.CardsOf([]rich.Card(nil)) != nil {
		t.Error("no cards map to nil")
	}
	got := api.CardsOf([]rich.Card{{Color: "good", TitleLink: "https://ci.example.org", Fields: []rich.CardField{{Title: "Build", Value: "42", Short: true}}}})
	if got == nil || len(*got) != 1 {
		t.Fatalf("cards %v", got)
	}
	c := (*got)[0]
	if *c.Color != "good" || *c.TitleLink != "https://ci.example.org" || !(*c.Fields)[0].Short || *(*c.Fields)[0].Value != "42" {
		t.Errorf("card %+v", c)
	}
}
