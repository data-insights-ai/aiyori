// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package hooks

import (
	"slices"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// The kinds a destination pattern names.
var destinationKinds = []string{string(module.DestinationMail), runs.DestinationHost, string(module.DestinationFolder), string(module.DestinationFile)}

// DestinationPattern says p names destinations: mail:<address>,
// mail:@<domain>, host:<name>, host:*.<domain> (one label below),
// host:**.<domain> (the domain and every name below it), folder:<id> or
// file:<id>.
func DestinationPattern(p string) bool {
	kind, value, ok := strings.Cut(p, ":")
	if !ok || value == "" || !slices.Contains(destinationKinds, kind) {
		return false
	}
	switch kind {
	case string(module.DestinationMail):
		local, domain, ok := strings.Cut(value, "@")
		return ok && !strings.ContainsAny(local, " *") && validHost(domain)
	case runs.DestinationHost:
		host := strings.TrimPrefix(strings.TrimPrefix(value, "**."), "*.")
		return validHost(host)
	}
	return !strings.ContainsAny(value, " */")
}

// validHost says s is a domain name of at least two labels.
func validHost(s string) bool {
	labels := strings.Split(s, ".")
	if len(labels) < 2 || len(s) > 253 {
		return false
	}
	for _, l := range labels {
		if l == "" || len(l) > 63 || strings.Trim(l, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-") != "" {
			return false
		}
	}
	return true
}

// destinationMatches reports whether the target value matches the
// destination pattern p; isDestination is false when p is no destination
// pattern, which the caller matches as any other.
func destinationMatches(p, value string) (ok, isDestination bool) {
	if !DestinationPattern(p) {
		return false, false
	}
	pk, pv, _ := strings.Cut(p, ":")
	vk, vv, found := strings.Cut(value, ":")
	if !found || pk != vk {
		return false, true
	}
	switch pk {
	case string(module.DestinationMail):
		if domain, ok := strings.CutPrefix(pv, "@"); ok {
			_, vd, _ := strings.Cut(vv, "@")
			return strings.EqualFold(domain, vd), true
		}
		return strings.EqualFold(pv, vv), true
	case runs.DestinationHost:
		return hostMatches(strings.ToLower(pv), strings.ToLower(vv)), true
	}
	return pv == vv, true
}

// hostMatches matches a host against name, *.domain (one label below)
// or **.domain (the domain and every name below it).
func hostMatches(pattern, host string) bool {
	if domain, ok := strings.CutPrefix(pattern, "**."); ok {
		return host == domain || strings.HasSuffix(host, "."+domain)
	}
	if domain, ok := strings.CutPrefix(pattern, "*."); ok {
		label, ok := strings.CutSuffix(host, "."+domain)
		return ok && label != "" && !strings.Contains(label, ".")
	}
	return host == pattern
}
