// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package hooks

import (
	"slices"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox/browser"
)

// admits reports whether the allow rule h passes the call c: its tool, and
// every place c acts on (placesOf), where a rule that denies or asks
// applies to any one of them. A call that names no such place passes by
// any of its targets.
func (h Hook) admits(c runs.HookCall) bool {
	if !h.applies(c) {
		return false
	}
	if len(h.Targets) == 0 {
		return true
	}
	places := placesOf(c)
	// What is left of the targets names the call as a whole: its tool, its
	// script, the run's channel.
	whole := slices.ContainsFunc(c.Targets, func(t string) bool {
		return matches(h.Targets, t) && !slices.ContainsFunc(places, func(p place) bool { return slices.Contains(p.targets, t) })
	})
	return !slices.ContainsFunc(places, func(p place) bool {
		return !slices.ContainsFunc(p.targets, func(t string) bool { return matches(h.Targets, t) }) && (!whole || h.names(p))
	})
}

// names says one of h's targets is of p's kind: such a rule means those
// places alone, so nothing else of the call vouches for p.
func (h Hook) names(p place) bool {
	return slices.ContainsFunc(h.Targets, func(t string) bool {
		return slices.ContainsFunc(p.kinds, func(kind string) bool { return strings.HasPrefix(t, kind) })
	})
}

// place is one of the places a call acts on: the targets that name it,
// and how the targets of its kind start.
type place struct {
	targets []string
	kinds   []string
}

// The starts of the targets that name one place each.
const (
	workspacePrefix = "workspace/"
	channelPrefix   = "channels/"
	browserPrefix   = "browser/"
	webPrefix       = "web/"
)

// placesOf are the places c acts on, each of which an allow rule must
// name: its destinations, its workspace files and the channels it names
// besides the run's own.
func placesOf(c runs.HookCall) []place {
	var out []place
	for _, d := range c.Destinations {
		out = append(out, placeOf(d, c.Targets))
	}
	for _, t := range c.Targets {
		switch {
		case strings.HasPrefix(t, workspacePrefix):
			out = append(out, place{targets: []string{t}, kinds: []string{workspacePrefix}})
		case strings.HasPrefix(t, channelPrefix) && t != channelPrefix+c.ChannelID.String():
			out = append(out, place{targets: []string{t}, kinds: []string{channelPrefix}})
		}
	}
	return out
}

// placeOf is the destination d of a call with targets: a host also by its
// web/ and browser/ targets and by "browser", which stands for every host
// (hostTargets), a page's form as its host, and recipients the call does
// not name as mail.
func placeOf(d runs.Destination, targets []string) place {
	p := place{targets: []string{d.Target()}, kinds: []string{d.Kind + ":"}}
	switch {
	case d.Kind == runs.DestinationHost || d.Kind == runs.DestinationForm:
		p.targets = append(p.targets, runs.Destination{Kind: runs.DestinationHost, Value: d.Value}.Target())
		p.kinds = append(p.kinds, runs.DestinationHost+":", browserPrefix, webPrefix)
		for _, t := range hostTargets(d.Value) {
			if slices.Contains(targets, t) {
				p.targets = append(p.targets, t)
			}
		}
	case d.Implicit():
		p.kinds = append(p.kinds, string(module.DestinationMail)+":")
	}
	return p
}

// hostTargets are the targets that name host in a browser's and in a web
// tool's call.
func hostTargets(host string) []string {
	out := []string{strings.TrimSuffix(browserPrefix, "/")}
	for _, t := range browser.HostTargets(host) {
		out = append(out, t, webPrefix+strings.TrimPrefix(t, browserPrefix))
	}
	return out
}
