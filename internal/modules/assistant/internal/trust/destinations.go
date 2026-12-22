// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package trust

import (
	"regexp"
	"slices"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox/browser"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// Known marks the destinations the deterministic check knows (docs/explanation/trust-rules.md):
// written in the person's own words, each compared as a whole normalized
// value (spoken). A URL only a tool result named stays new, whatever its
// host: whoever wrote the result chose it. A target rule makes one known
// too, which the chain decides; a reply's thread, an event's attendees or
// a page's form never are.
func Known(ds []runs.Destination, words []string) []runs.Destination {
	if len(ds) == 0 {
		return nil
	}
	said := spokenIn(strings.Join(words, "\n"))
	out := slices.Clone(ds)
	for i, d := range out {
		switch {
		case d.Unnamed():
			out[i].Known = false
		case d.Known, said.knows(d):
			out[i].Known = true
		}
	}
	return out
}

// Seen says whether a call's destinations were all known, some new, or
// none named, as the audit records it.
func Seen(ds []runs.Destination) string {
	switch {
	case len(ds) == 0:
		return ""
	case slices.ContainsFunc(ds, func(d runs.Destination) bool { return !d.Known }):
		return "new"
	}
	return "known"
}

// wordToken is a word of a text that may be an address, a URL, a host or
// an id: what lies between spaces, brackets, quotes and separators.
var wordToken = regexp.MustCompile("[^\\s<>()\\[\\]{}\"'`,;!|]+")

// spoken is what a text names, each normalized: its mail addresses
// (connectors.AccountAddress), its hosts (canonical, as browsers read
// them, IDNA included), its words as written, and the text in lower case
// for a search query.
type spoken struct {
	mails, hosts, tokens map[string]bool
	lower                string
}

// spokenIn parses text into what it names. A destination is known only
// as a whole value: "evil.com" is not in "notevil.com", nor an address
// in a longer one.
func spokenIn(text string) spoken {
	s := spoken{mails: map[string]bool{}, hosts: map[string]bool{}, tokens: map[string]bool{}, lower: strings.ToLower(text)}
	for _, w := range wordToken.FindAllString(text, -1) {
		w = strings.TrimRight(w, ".:?")
		s.tokens[w] = true
		if address := strings.TrimPrefix(w, "mailto:"); !strings.Contains(address, "://") && strings.Count(address, "@") == 1 {
			s.mails[connectors.AccountAddress(address)] = true
		}
	}
	for _, h := range browser.HostsIn(text) {
		s.hosts[h] = true
	}
	return s
}

// knows says the text names d, or for a URL's host the URL itself.
func (s spoken) knows(d runs.Destination) bool {
	switch d.Kind {
	case string(module.DestinationMail):
		return s.mails[connectors.AccountAddress(d.Value)]
	case runs.DestinationHost:
		host, err := browser.NavigateHost("https://" + d.Value)
		return err == nil && s.hosts[host] || d.Raw != "" && s.tokens[d.Raw]
	case runs.DestinationQuery:
		return strings.Contains(s.lower, strings.ToLower(strings.TrimSpace(d.Value)))
	}
	return s.tokens[d.Value]
}
