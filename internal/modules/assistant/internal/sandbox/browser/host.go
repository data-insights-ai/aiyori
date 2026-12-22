// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package browser reads hosts as Chromium goes to them, so a rule on
// browser/<host> holds for every spelling (docs/explanation/agent-tools.md).
package browser

import (
	"errors"
	"math"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/idna"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// errHost is a host no browser would go to.
var errHost = errors.New("not a host")

// canonicalHost is host as Chromium goes to it, after the WHATWG URL
// standard's host parser, so a rule on browser/<host> matches every
// spelling of it: lower case, IDNA to punycode (UTS 46, nontransitional),
// without a trailing dot, an IPv4 address in any of its forms (hex,
// octal, decimal, fewer than four parts) as four decimals, an IPv6
// literal in brackets in its shortest form, an IPv4-mapped one as its
// IPv4 address. IPv6 literals that embed an IPv4 address otherwise
// (IPv4-compatible, NAT64) are no host. browse.mjs does the same with the
// URL parser of Node, for every request of the browser.
func canonicalHost(host string) (string, error) {
	if inner, ok := strings.CutPrefix(host, "["); ok {
		inner, ok = strings.CutSuffix(inner, "]")
		addr, err := netip.ParseAddr(inner)
		if !ok || err != nil || !addr.Is6() || addr.Zone() != "" || embedsIPv4(addr) {
			return "", errHost
		}
		if addr.Is4In6() {
			return addr.Unmap().String(), nil
		}
		return "[" + addr.String() + "]", nil
	}
	ascii, err := whatwg.ToASCII(host)
	if err != nil || ascii == "" {
		return "", errHost
	}
	ascii = strings.TrimSuffix(strings.ToLower(ascii), ".")
	if ipv4, ok, err := parseIPv4(ascii); ok {
		return ipv4, err
	}
	if ascii == "" || strings.ContainsAny(ascii, " %/:?#@[]\\<>^|") {
		return "", errHost
	}
	return ascii, nil
}

// parseIPv4 reads host as the URL standard's IPv4 parser does: ok when
// its last part is a number, which makes it an address or no host at all.
func parseIPv4(host string) (string, bool, error) {
	parts := strings.Split(host, ".")
	if _, err := ipv4Number(parts[len(parts)-1]); err != nil {
		return "", false, nil
	}
	if len(parts) > 4 {
		return "", true, errHost
	}
	var n uint64
	for i, p := range parts {
		v, err := ipv4Number(p)
		last := i == len(parts)-1
		if err != nil || (!last && v > 255) || (last && v >= uint64(math.Pow(256, float64(5-len(parts))))) {
			return "", true, errHost
		}
		if last {
			n += v
		} else {
			n += v << (8 * (3 - i))
		}
	}
	b := [4]byte{byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)}
	return netip.AddrFrom4(b).String(), true, nil
}

// ipv4Number is one part of an IPv4 address: decimal, hex after 0x, or
// octal after a leading 0.
func ipv4Number(p string) (uint64, error) {
	base := 10
	switch {
	case p == "":
		return 0, errHost
	case strings.HasPrefix(p, "0x"), strings.HasPrefix(p, "0X"):
		p, base = p[2:], 16
		if p == "" {
			return 0, nil
		}
	case len(p) > 1 && p[0] == '0':
		p, base = p[1:], 8
	}
	return strconv.ParseUint(p, base, 32)
}

// NavigateHost is the canonical host of an http(s) URL a step navigates
// to. A URL with credentials, a backslash or a control character is
// refused, since browsers and Go read those differently.
func NavigateHost(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Opaque != "" || len(raw) > runs.MaxBrowserURL ||
		strings.ContainsFunc(raw, func(r rune) bool { return r == '\\' || r < 0x20 || r == 0x7f }) {
		return "", runs.ErrBrowserSteps
	}
	host := u.Hostname()
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	canonical, err := canonicalHost(host)
	if err != nil {
		return "", runs.ErrBrowserSteps
	}
	return canonical, nil
}

// whatwg is the URL standard's domain to ASCII: UTS 46 nontransitional,
// CheckBidi and CheckJoiners, without STD3 rules, CheckHyphens or DNS
// lengths, so an underscore or a leading hyphen is a host as in Chromium.
var whatwg = idna.New(idna.MapForLookup(), idna.Transitional(false), idna.BidiRule(), idna.CheckJoiners(true),
	idna.StrictDomainName(false), idna.CheckHyphens(false), idna.VerifyDNSLength(false))

// nat64 are the NAT64 prefixes, which reach an IPv4 address through a
// gateway (RFC 6052, RFC 8215).
var nat64 = []netip.Prefix{netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("64:ff9b:1::/48")}

// embedsIPv4 reports an IPv6 address that stands for an IPv4 one other
// than by mapping: IPv4-compatible (::a.b.c.d) or NAT64.
func embedsIPv4(a netip.Addr) bool {
	b := a.As16()
	compatible := !a.Is4In6() && a != netip.IPv6Unspecified() && a != netip.IPv6Loopback() && [12]byte(b[:12]) == [12]byte{}
	return compatible || nat64[0].Contains(a) || nat64[1].Contains(a)
}

// HostTargets are what hooks match of a host: browser/<host>, and for a
// domain browser/.<domain> of it and of each parent, so a rule on
// browser/.evil.example covers evil.example and every name under it.
// browse.mjs builds the same for every request.
func HostTargets(host string) []string {
	if host == "" {
		return nil
	}
	targets := []string{"browser/" + host}
	if _, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		return targets
	}
	for d := host; d != ""; {
		targets = append(targets, "browser/."+d)
		_, d, _ = strings.Cut(d, ".")
	}
	return targets
}

// NavigatedHost is the canonical host a navigate step goes to; empty for
// another step.
func NavigatedHost(s runs.BrowserStep) string {
	if s.Action != "navigate" {
		return ""
	}
	host, err := NavigateHost(s.URL)
	if err != nil {
		return ""
	}
	return host
}

// NavigatedHosts are the canonical hosts the steps navigate to, each
// once: what the driver may go to although a confirm rule covers it, and
// what the audit names.
func NavigatedHosts(steps []runs.BrowserStep) []string {
	hosts := []string{}
	for _, s := range steps {
		if h := NavigatedHost(s); h != "" && !slices.Contains(hosts, h) {
			hosts = append(hosts, h)
		}
	}
	return hosts
}

// hostToken is a word of a message that may be a URL or a host.
var hostToken = regexp.MustCompile("[^\\s<>()\\[\\]{}\"'`,;!*|]+")

// HostsIn are the canonical hosts a message's text names, as URLs or
// bare names with a dot.
func HostsIn(text string) []string {
	var hosts []string
	for _, word := range hostToken.FindAllString(text, -1) {
		word = strings.TrimRight(word, ".:?")
		if !strings.Contains(word, "://") {
			if !strings.Contains(word, ".") {
				continue
			}
			word = "http://" + word
		}
		if h, err := NavigateHost(word); err == nil && !slices.Contains(hosts, h) {
			hosts = append(hosts, h)
		}
	}
	return hosts
}
