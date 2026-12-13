// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package browser

import "testing"

// Hosts are read as the URL standard reads them (Chromium): IDNA without
// STD3 rules or hyphen checks, an IPv4-mapped IPv6 literal as its IPv4.
func TestHostsAreReadAsChromiumReadsThem(t *testing.T) {
	cases := map[string]string{
		"my_host.Example.":  "my_host.example",
		"-lead.example":     "-lead.example",
		"xn--mnchen-3ya.de": "xn--mnchen-3ya.de",
		"MÜNCHEN.de":        "xn--mnchen-3ya.de",
		"[::FFFF:10.0.0.1]": "10.0.0.1",
		"[0:0::1]":          "[::1]",
		"0300.0250.1.1":     "192.168.1.1",
		"3232235777":        "192.168.1.1",
	}
	for in, want := range cases {
		if got, err := canonicalHost(in); err != nil || got != want {
			t.Errorf("%s: %q, %v, want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"[64:ff9b::a00:1]", "[64:ff9b:1::1]", "[::a00:1]", "1.2.3.256", "a b.example", "[fe80::1%eth0]"} {
		if got, err := canonicalHost(in); err == nil {
			t.Errorf("%s: %q, want no host", in, got)
		}
	}
}
