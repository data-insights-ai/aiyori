// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package letter is how every mail of the delivery module looks: one
// Letter, written once, becomes the plain text and the HTML of a mail
// (multipart/alternative), the workspace's name and logo in its header
// and the logo an inline image (cid:), never a remote one. The HTML is
// laid out in tables with inline styles, which Gmail, Outlook and Apple
// Mail all show, in the design system's colors and type; a client that
// knows prefers-color-scheme shows it dark. Every text in it is escaped
// by html/template, so neither the workspace's name nor what a person
// named (a passkey, a key, a conversation) can add markup or links.
package letter

import (
	"bytes"
	_ "embed" // Aiyori's own logo, the fallback
	"html/template"
	"image/png"
	"strings"
	"unicode"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
)

// DefaultName is the sender's and the header's name of a workspace
// without one.
const DefaultName = "Aiyori"

// LogoID is the Content-ID of the logo: the HTML shows it as cid:LogoID.
const LogoID = "logo@aiyori"

// maxName is the most characters of the workspace's name a mail shows.
const maxName = 80

//go:embed aiyori.png
var aiyoriLogo []byte

// Action is the one thing a mail asks: a button in the HTML, its lead and
// its link in the plain text, and the link as text under the button for
// a client that does not follow it.
type Action struct {
	Lead, Label, URL string
}

// Item is a line of a List, with a link or without.
type Item struct {
	Text, URL string
}

// List is a titled list of items, as a digest's conversations.
type List struct {
	Title string
	Items []Item
}

// Letter is a mail before it is written: what it says, in that order,
// in the recipient's language.
type Letter struct {
	Language string
	Brand    delivery.Brand
	// Host is where the workspace is opened, which the footer names.
	Host    string
	Subject string
	Intro   []string
	Lists   []List
	Action  *Action
	Outro   []string
	// Footer says why the recipient gets the mail; Manage, when set, is
	// where they change that.
	Footer []string
	Manage *Item
}

// Mail is the letter to an address: its plain text, its HTML and the
// logo the HTML shows, from the workspace's name.
func (l Letter) Mail(to string) delivery.Mail {
	name := Name(l.Brand.Name)
	logo := l.Brand.Logo
	if len(logo) == 0 {
		logo = aiyoriLogo
	}
	return delivery.Mail{
		To: to, FromName: name, Subject: l.Subject, Text: l.Text(), HTML: l.HTML(),
		Inline: []delivery.Inline{{ContentID: LogoID, Type: "image/png", Data: logo}},
	}
}

// Name is the workspace's name as a mail shows it: without control
// characters or line breaks, at most maxName characters, DefaultName when
// empty.
func Name(raw string) string {
	clean := strings.Join(strings.FieldsFunc(raw, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if r := []rune(clean); len(r) > maxName {
		clean = string(r[:maxName])
	}
	if clean == "" {
		return DefaultName
	}
	return clean
}

// Text is the plain text part: paragraphs apart by a blank line, a list's
// links on their own lines, and the footer after the signature dashes.
func (l Letter) Text() string {
	var blocks []string
	blocks = append(blocks, l.Intro...)
	for _, list := range l.Lists {
		lines := []string{list.Title}
		for _, it := range list.Items {
			line := "- " + it.Text
			if it.URL != "" {
				line += "\n  " + it.URL
			}
			lines = append(lines, line)
		}
		blocks = append(blocks, strings.Join(lines, "\n"))
	}
	if l.Action != nil {
		blocks = append(blocks, l.Action.Lead+"\n"+l.Action.URL)
	}
	blocks = append(blocks, l.Outro...)
	footer := append([]string{}, l.Footer...)
	if l.Manage != nil {
		footer = append(footer, l.Manage.Text+": "+l.Manage.URL)
	}
	footer = append(footer, Name(l.Brand.Name)+" · "+l.Host)
	blocks = append(blocks, "-- \n"+strings.Join(footer, "\n"))
	return strings.Join(blocks, "\n\n") + "\n"
}

// HTML is the HTML part.
func (l Letter) HTML() string {
	w, h := logoSize(l.Brand.Logo)
	var b bytes.Buffer
	err := page.Execute(&b, view{
		Letter: l, Name: Name(l.Brand.Name), Lang: lang(l.Language),
		Logo: template.URL("cid:" + LogoID), LogoWidth: w, LogoHeight: h, //nolint:gosec // a constant cid: URL, which html/template would refuse as unsafe
		Fallback: say(l.Language, "fallback"), Colors: colors,
	})
	if err != nil { // the template is fixed and its data plain strings: a failure is a bug
		panic("letter: " + err.Error())
	}
	return b.String()
}

// logoBox is the most CSS pixels the header shows the logo at.
const logoBox = 48

// logoSize is the logo's size in the header: within logoBox high and four
// times as wide, keeping its aspect.
func logoSize(logo []byte) (int, int) {
	if len(logo) == 0 {
		logo = aiyoriLogo
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(logo))
	if err != nil || cfg.Width == 0 || cfg.Height == 0 {
		return logoBox, logoBox
	}
	scale := min(float64(logoBox)/float64(cfg.Height), float64(4*logoBox)/float64(cfg.Width))
	return max(1, int(float64(cfg.Width)*scale)), max(1, int(float64(cfg.Height)*scale))
}

// lang is the HTML's language: one of the app's, English otherwise.
func lang(l string) string {
	switch l {
	case "de", "es":
		return l
	}
	return "en"
}

type view struct {
	Letter
	Name, Lang            string
	Logo                  template.URL
	LogoWidth, LogoHeight int
	Fallback              string
	Colors                palette
}
