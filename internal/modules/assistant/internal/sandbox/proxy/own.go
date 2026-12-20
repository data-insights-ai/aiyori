// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package proxy

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/bds421/rho-kit/core/v2/redact"
	"github.com/bds421/rho-kit/security/v2/netutil"
)

// OwnRanges are what Aiyori's own public address may resolve to besides
// public addresses: a host behind NAT or on a private network (RFC 1918).
// Loopback is the proxy itself; link-local, carrier-grade NAT (which holds
// a metadata service) and the rest stay refused (rho-kit).
var OwnRanges = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
}

// Dialers returns the proxy's two dialers for Aiyori's public address
// publicURL (docs/explanation/agent-tools.md). public dials what base dials (nil: public
// addresses only, rho-kit's guard) but never an address the public name
// resolves to, on any port, so a sandbox without a run's credential
// reaches nothing of Aiyori, by name, literal or another name. own
// dials public addresses and the public name and port exactly, also where
// the name resolves into ranges; AllowOwn hands it to a run's verified
// tunnel, whose client checks that name's certificate. An empty publicURL
// gives base and no own.
func Dialers(publicURL string, base Dialer, ranges ...netip.Prefix) (public, own Dialer, err error) {
	if base == nil {
		base = netutil.SSRFSafeDialer(nil)
	}
	if publicURL == "" {
		return base, nil, nil
	}
	u, err := url.Parse(publicURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return nil, nil, redact.Safe("sandbox proxy: PUBLIC_URL is not https://host")
	}
	host, port := strings.ToLower(u.Hostname()), 443
	if p := u.Port(); p != "" {
		if port, err = strconv.Atoi(p); err != nil {
			return nil, nil, redact.Safe("sandbox proxy: PUBLIC_URL has no port number")
		}
	}
	public = withoutOwn(base, host)
	if net.ParseIP(host) != nil {
		// An address is no name a certificate proves: only a public one.
		return public, netutil.SSRFSafeDialer(nil), nil
	}
	allowed := func(_ context.Context, h string, p int) (bool, error) { return h == host && p == port, nil }
	return public, netutil.EgressDialer(netutil.WithEgressHosts(allowed), netutil.WithEgressInternalRanges(ranges...)), nil
}

// withoutOwn dials with base and refuses a connection that reached an
// address host resolves to now, before anything is sent on it.
func withoutOwn(base Dialer, host string) Dialer {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		conn, err := base(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		owns, err := ownAddrs(ctx, host)
		remote, perr := netip.ParseAddrPort(conn.RemoteAddr().String())
		if err != nil || perr != nil || slices.Contains(owns, remote.Addr().Unmap()) {
			_ = conn.Close()
			return nil, fmt.Errorf("%w: Aiyori's own address needs a run's credential", netutil.ErrEgressRefused)
		}
		return conn, nil
	}
}

// ownAddrs are the addresses host resolves to, unmapped.
func ownAddrs(ctx context.Context, host string) ([]netip.Addr, error) {
	if ip, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{ip.Unmap()}, nil
	}
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	for i, a := range addrs {
		addrs[i] = a.Unmap()
	}
	return addrs, nil
}
