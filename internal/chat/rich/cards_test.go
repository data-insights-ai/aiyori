// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package rich_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat/rich"
)

func TestCardsKeepWhatMattermostAndSlackSendAndDropWhatTheyIgnore(t *testing.T) {
	got, err := rich.CheckCards([]rich.Card{
		{Color: "#36A64F", Title: " Build 42 ", TitleLink: "https://ci.example.org/42", Text: "**passed**",
			Fields: []rich.CardField{{Title: "Branch", Value: "main", Short: true}, {}}},
		{Color: "F00", AuthorName: "CI", AuthorLink: "javascript:alert(1)", Footer: "ci"},
		{Color: "danger"},
		{Color: "red", Title: "Deploy", TitleLink: "ftp://example.org"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("cards %+v: the empty one is left out", got)
	}
	if c := got[0]; c.Color != "#36a64f" || c.Title != "Build 42" || c.TitleLink != "https://ci.example.org/42" || len(c.Fields) != 1 {
		t.Errorf("first %+v", c)
	}
	if c := got[1]; c.Color != "#ff0000" || c.AuthorLink != "" {
		t.Errorf("second %+v: a short color grows, a script link goes", c)
	}
	if c := got[2]; c.Color != "" || c.TitleLink != "" {
		t.Errorf("third %+v: an unknown color and an ftp link go", c)
	}
}

func TestCardsHaveLimits(t *testing.T) {
	full := rich.Card{Text: strings.Repeat("a", 8000)} // at the limit of one card's text
	for name, cards := range map[string][]rich.Card{
		"count":  make([]rich.Card, rich.MaxCards+1),
		"fields": {{Fields: make([]rich.CardField, rich.MaxCardFields+1)}},
		"text":   {{Text: strings.Repeat("a", 8001)}},
		"total":  {full, full, full, full, full, {Title: "one more"}},
	} {
		if _, err := rich.CheckCards(cards); !errors.Is(err, rich.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestCardsTextIsWhatSearchAndExportsRead(t *testing.T) {
	text := rich.CardsText([]rich.Card{{
		Pretext: "Deploy", Title: "v1.2", Text: "live", Fields: []rich.CardField{{Title: "Env", Value: "prod"}, {Value: "eu"}}, Footer: "ci",
	}})
	if text != "Deploy\nv1.2\nlive\nEnv: prod\neu\nci" {
		t.Errorf("text %q", text)
	}
}
