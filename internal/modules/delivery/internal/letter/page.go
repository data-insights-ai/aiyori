// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package letter

import (
	_ "embed" // the page
	"html/template"
)

// palette is the design system's colors a mail uses (@data-insights-ai/ui's
// tokens, which web/src/features/delivery/mailColors.test.ts holds these
// to). Light is the default, for every client; dark applies where a
// client knows prefers-color-scheme. Each pair of text and ground passes
// WCAG 2.2 AA.
type palette struct {
	Ground, Surface, Border, Ink, Muted, Link, Button, ButtonInk template.CSS
	DarkGround, DarkSurface, DarkBorder, DarkInk, DarkMuted      template.CSS
	DarkLink, DarkButton, DarkButtonInk                          template.CSS
	Font, Display                                                template.CSS
}

var colors = palette{
	Ground:    "#f4efe3", // --di-paper-ground
	Surface:   "#ffffff", // --di-paper-surface
	Border:    "#e2dac8", // the ring of --di-elevation-surface
	Ink:       "#0a1f44", // --di-navy-900, --di-text
	Muted:     "#3d4a66", // --di-navy-600, --di-text-muted
	Link:      "#1d4280", // --di-navy-700
	Button:    "#0a1f44", // --di-fill-strong
	ButtonInk: "#ffffff", // --di-paper-plane, --di-text-on-strong

	DarkGround:    "#0d1a30", // --di-night-ground
	DarkSurface:   "#14243f", // --di-night-surface
	DarkBorder:    "#1c2e4d", // --di-night-inset
	DarkInk:       "#f2f0e6", // --di-night-ink
	DarkMuted:     "#c9d2e6", // --di-night-muted
	DarkLink:      "#d9b45e", // --di-gold-400, --di-seal-ink in the dark
	DarkButton:    "#f2f0e6", // --di-night-ink, --di-fill-strong in the dark
	DarkButtonInk: "#0a1f44", // --di-navy-900

	Font:    `"IBM Plex Sans", "Helvetica Neue", Helvetica, Arial, sans-serif`, // --di-font-sans
	Display: `"Space Grotesk", "Helvetica Neue", Helvetica, Arial, sans-serif`, // --di-font-grotesk
}

// pageHTML is the HTML of every mail. The logo stands on a white tile in
// both schemes, so a dark logo stays visible on the dark ground.
//
//go:embed page.html
var pageHTML string

var page = template.Must(template.New("letter").Parse(pageHTML))
