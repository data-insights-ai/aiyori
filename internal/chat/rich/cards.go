// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package rich

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Card is a structured block under a message's text: Mattermost's
// message attachment and Slack's legacy attachment, which tools post
// through incoming webhooks. Pretext, text and field values are Markdown,
// rendered like a message's text. Title, author and footer are plain
// text. Links are http or https. Images (image_url, author_icon,
// footer_icon) are not kept, because showing them would load them from
// the sender's host in every reader's browser.
type Card struct {
	// Color is the bar beside the card: "#rrggbb", or good, warning or
	// danger; empty for the default.
	Color      string      `json:"color,omitzero"`
	Pretext    string      `json:"pretext,omitzero"`
	AuthorName string      `json:"authorName,omitzero"`
	AuthorLink string      `json:"authorLink,omitzero"`
	Title      string      `json:"title,omitzero"`
	TitleLink  string      `json:"titleLink,omitzero"`
	Text       string      `json:"text,omitzero"`
	Fields     []CardField `json:"fields,omitzero"`
	Footer     string      `json:"footer,omitzero"`
}

// CardField is a titled value of a card; a short one may share its row
// with the next short one.
type CardField struct {
	Title string `json:"title,omitzero"`
	Value string `json:"value,omitzero"`
	Short bool   `json:"short,omitzero"`
}

// The limits of a message's cards, which the API contract states too.
const (
	MaxCards      = 10
	MaxCardFields = 20
	// maxCardsText bounds the characters of all of a message's cards
	// together, as maxMessage bounds its text.
	maxCardsText = 40000
)

// The longest of each part of a card, in characters.
var cardLimits = map[string]int{
	"pretext": 4000, "authorName": 250, "authorLink": 2048, "title": 250, "titleLink": 2048,
	"text": 8000, "footer": 250, "fields.title": 250, "fields.value": 2000,
}

var hexColor = regexp.MustCompile(`^#([0-9a-f]{3}|[0-9a-f]{6})$`)

// CheckCards trims a message's cards and refuses those past the limits.
// It is lenient where Mattermost and Slack are: a color or link it cannot
// use is dropped and an empty card left out, so a tool written for them
// posts.
func CheckCards(in []Card) ([]Card, error) {
	if len(in) > MaxCards {
		return nil, fmt.Errorf("%w: cards: at most %d", ErrInvalid, MaxCards)
	}
	out := make([]Card, 0, len(in))
	total := 0
	for i, c := range in {
		if len(c.Fields) > MaxCardFields {
			return nil, fmt.Errorf("%w: cards[%d].fields: at most %d", ErrInvalid, i, MaxCardFields)
		}
		c = trimCard(c)
		n, err := cardLength(i, c)
		if err != nil {
			return nil, err
		}
		if total += n; total > maxCardsText {
			return nil, fmt.Errorf("%w: cards: at most %d characters together", ErrInvalid, maxCardsText)
		}
		if n > 0 {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func trimCard(c Card) Card {
	c.Color = cardColor(c.Color)
	c.AuthorLink, c.TitleLink = webLink(c.AuthorLink), webLink(c.TitleLink)
	for _, s := range []*string{&c.Pretext, &c.AuthorName, &c.Title, &c.Text, &c.Footer} {
		*s = strings.TrimSpace(*s)
	}
	fields := c.Fields[:0:0]
	for _, f := range c.Fields {
		f.Title, f.Value = strings.TrimSpace(f.Title), strings.TrimSpace(f.Value)
		if f.Title != "" || f.Value != "" {
			fields = append(fields, f)
		}
	}
	c.Fields = fields
	if c.AuthorName == "" {
		c.AuthorLink = ""
	}
	if c.Title == "" {
		c.TitleLink = ""
	}
	return c
}

// cardLength counts a card's characters, refusing a part past its limit;
// 0 for a card with nothing to show.
func cardLength(i int, c Card) (int, error) {
	parts := map[string]string{"pretext": c.Pretext, "authorName": c.AuthorName, "authorLink": c.AuthorLink, "title": c.Title,
		"titleLink": c.TitleLink, "text": c.Text, "footer": c.Footer}
	total := 0
	check := func(name, s string) error {
		n := utf8.RuneCountInString(s)
		if n > cardLimits[name] {
			return fmt.Errorf("%w: cards[%d].%s: at most %d characters", ErrInvalid, i, name, cardLimits[name])
		}
		total += n
		return nil
	}
	for name, s := range parts {
		if err := check(name, s); err != nil {
			return 0, err
		}
	}
	for _, f := range c.Fields {
		if err := check("fields.title", f.Title); err != nil {
			return 0, err
		}
		if err := check("fields.value", f.Value); err != nil {
			return 0, err
		}
	}
	return total, nil
}

// cardColor is a color Mattermost or Slack takes, in one spelling; empty
// for any other.
func cardColor(raw string) string {
	c := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case c == "good" || c == "warning" || c == "danger":
		return c
	case !strings.HasPrefix(c, "#") && hexColor.MatchString("#"+c):
		c = "#" + c
	case !hexColor.MatchString(c):
		return ""
	}
	if len(c) == 4 {
		c = string([]byte{'#', c[1], c[1], c[2], c[2], c[3], c[3]})
	}
	return c
}

// webLink is an http or https link with a host; empty for any other, so
// no javascript: or data: link reaches a reader.
func webLink(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return ""
	}
	return u.String()
}

// CardsText is the text of cards for search, an assistant and exports:
// each part on a line of its own, fields as "title: value".
func CardsText(cards []Card) string {
	var b strings.Builder
	line := func(s string) {
		if s != "" {
			b.WriteString(s + "\n")
		}
	}
	for _, c := range cards {
		for _, s := range []string{c.Pretext, c.AuthorName, c.Title, c.Text} {
			line(s)
		}
		for _, f := range c.Fields {
			line(strings.TrimPrefix(f.Title+": "+f.Value, ": "))
		}
		line(c.Footer)
	}
	return strings.TrimSuffix(b.String(), "\n")
}
