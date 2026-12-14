// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package letter_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/letter"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/letter/lettertest"
)

// hostile is what a workspace's admin or a person could name things.
const hostile = `Evil <script>alert(1)</script><img src="https://tracker.example/p.gif"> & "Co"`

func hostileLetter(brand delivery.Brand) letter.Letter {
	return letter.Letter{
		Language: "en", Brand: brand, Host: "chat.example", Subject: "About " + hostile,
		Intro:  []string{"The passkey " + hostile + " was added."},
		Lists:  []letter.List{{Title: hostile, Items: []letter.Item{{Text: hostile, URL: "https://chat.example/channels/1"}, {Text: "Mentions: 2"}}}},
		Action: &letter.Action{Lead: "Open:", Label: hostile, URL: "https://chat.example/join#t"},
		Outro:  []string{hostile}, Footer: []string{hostile},
		Manage: &letter.Item{Text: hostile, URL: "https://chat.example/settings/notifications"},
	}
}

func TestWhatPeopleNamedIsTextNeverMarkup(t *testing.T) {
	html := hostileLetter(delivery.Brand{Name: hostile}).HTML()
	for _, bad := range []string{"<script", `<img src="https`, "tracker.example/p.gif\""} {
		if strings.Contains(html, bad) {
			t.Errorf("the HTML holds %q:\n%s", bad, html)
		}
	}
	if !strings.Contains(html, "&lt;script&gt;") {
		t.Error("the name was not shown escaped")
	}
}

// links are the targets of every href and src.
var links = regexp.MustCompile(`(?:href|src)="([^"]*)"`)

func TestAMailLoadsNothingRemote(t *testing.T) {
	html := hostileLetter(delivery.Brand{Name: "Data Insights", Logo: lettertest.Logo(t, 96, 96)}).HTML()
	allowed := map[string]bool{
		"https://chat.example/join#t": true, "https://chat.example/channels/1": true,
		"https://chat.example/settings/notifications": true, "cid:" + letter.LogoID: true,
	}
	for _, m := range links.FindAllStringSubmatch(html, -1) {
		if !allowed[m[1]] {
			t.Errorf("the HTML refers to %q", m[1])
		}
	}
	if strings.Contains(html, "<link") || strings.Contains(html, "@import") || strings.Contains(html, "url(") {
		t.Error("the HTML loads a stylesheet or a font")
	}
}

func TestTheLogoIsInlineUnderItsContentID(t *testing.T) {
	logo := lettertest.Logo(t, 96, 48)
	m := letter.Letter{Language: "de", Brand: delivery.Brand{Name: "Data Insights", Logo: logo}, Host: "chat.example", Subject: "s"}.Mail("a@example.org")
	if len(m.Inline) != 1 || m.Inline[0].ContentID != letter.LogoID || string(m.Inline[0].Data) != string(logo) || m.Inline[0].Type != "image/png" {
		t.Fatalf("inline %+v", m.Inline)
	}
	if !strings.Contains(m.HTML, `src="cid:`+letter.LogoID+`" width="96" height="48"`) || !strings.Contains(m.HTML, `lang="de"`) {
		t.Errorf("the HTML does not show the logo at 96 × 48 in German:\n%s", m.HTML)
	}
	plain := letter.Letter{Host: "chat.example", Subject: "s"}.Mail("a@example.org")
	if len(plain.Inline) != 1 || len(plain.Inline[0].Data) == 0 || plain.FromName != letter.DefaultName {
		t.Errorf("a workspace without a logo or name: %+v", plain.Inline)
	}
}

func TestTheNameIsOneLineOfAtMost80Characters(t *testing.T) {
	for raw, want := range map[string]string{
		"":                       letter.DefaultName,
		"  \t\n ":                letter.DefaultName,
		"Data\r\nInsights\x00":   "Data Insights",
		strings.Repeat("a", 100): strings.Repeat("a", 80),
	} {
		if got := letter.Name(raw); got != want {
			t.Errorf("Name(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestThePlainTextHasTheLinkAndTheFooter(t *testing.T) {
	text := hostileLetter(delivery.Brand{Name: "Data Insights"}).Text()
	for _, want := range []string{
		"Open:\nhttps://chat.example/join#t", "- Mentions: 2", "\n  https://chat.example/channels/1", "\n-- \n", "Data Insights · chat.example\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
}
