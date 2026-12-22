// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"fmt"
	"strings"
	"uuid"
)

// BrowserTool is the name of the tool that uses a browser in a sandbox
// (docs/explanation/agent-tools.md).
const BrowserTool = "use_browser"

// The bounds of one browser run: its steps, its screenshots and what a
// step names. The model writes them.
const (
	MaxBrowserSteps  = 20
	MaxScreenshots   = 3
	MaxBrowserURL    = 2000
	MaxBrowserTarget = 300
	MaxBrowserText   = 2000
	MaxBrowserValues = 20
	MaxBrowserWait   = 10
)

// ErrBrowserSteps is the model's to read: the steps are outside their
// bounds.
var ErrBrowserSteps = fmt.Errorf("the steps are not valid: 1 to %d, at most %d screenshots, http(s) URLs only", MaxBrowserSteps, MaxScreenshots)

// Browser is how browser runs run (BROWSER_*): the image with Playwright
// MCP, pinned by digest, and what one run needs. A zero Image offers no
// browser.
type Browser struct {
	Image     string
	Resources Resources
}

// Digest is the image's Digest, which a run stores as its skill's.
func (b Browser) Digest() string {
	_, digest, _ := strings.Cut(b.Image, "@")
	return digest
}

// BrowserStep is one step of a browser run: an action of the driver
// (browse.mjs) and what it names.
type BrowserStep struct {
	Action   string   `json:"action"`
	URL      string   `json:"url,omitzero"`
	Element  string   `json:"element,omitzero"`
	Target   string   `json:"target,omitzero"`
	Text     string   `json:"text,omitzero"`
	Submit   bool     `json:"submit,omitzero"`
	Key      string   `json:"key,omitzero"`
	Values   []string `json:"values,omitzero"`
	Seconds  int      `json:"seconds,omitzero"`
	FullPage bool     `json:"fullPage,omitzero"`
}

// BrowserDone is what one step returned, as the run stores it and the
// model reads it: the screenshot is the attachment of the answer.
type BrowserDone struct {
	Action     string `json:"action"`
	OK         bool   `json:"ok"`
	Text       string `json:"text"`
	Screenshot string `json:"screenshot,omitzero"`
}

// BrowserTemplate is the id browser runs count under as a skill's runs
// do, for admission's limit per template and in sandbox_runs.skill_id.
var BrowserTemplate = uuid.MustParse("019ac7a0-0000-7000-8000-00000000b005")

// CommandTemplate is the id commands (run, docs/explanation/agent-tools.md#the-workspace) count under alike.
var CommandTemplate = uuid.MustParse("019ac7a0-0000-7000-8000-00000000c0dd")
