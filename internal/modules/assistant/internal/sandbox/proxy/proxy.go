// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package proxy is the only way out of the sandboxes of internet
// skills (docs/explanation/agent-tools.md): an HTTP proxy on their network and on egress that
// connects to public addresses only, checked after DNS on every
// connection by rho-kit's guard, so neither a name nor a redirect leads a
// script to Aiyori, the host, a private or a metadata address. Only a
// tunnel with the credential of a run whose person let its script read
// the channel (Signer, signed by the work role with the secret both
// share) reaches Aiyori's public address, by name and port (Dialers,
// AllowOwn). It speaks CONNECT, for https and any other TCP, and plain
// http requests.
package proxy

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/bds421/rho-kit/security/v2/netutil"
)

// Dialer connects to host:port; New's guard dials only public addresses.
type Dialer func(ctx context.Context, network, addr string) (net.Conn, error)

// Proxy serves the sandboxes' requests.
type Proxy struct {
	dial      Dialer
	transport *http.Transport
	log       *slog.Logger
	// own dials Aiyori's own address too (Dialers), for a tunnel whose
	// credential signer verifies; nil allows none.
	own    Dialer
	signer Signer
	now    func() time.Time
}

// idle closes a tunnel that carried nothing this long.
const idle = 5 * time.Minute

// New returns a proxy whose connections pass dial; nil dials through
// rho-kit's guard on the system resolver, public addresses only.
func New(dial Dialer, log *slog.Logger) *Proxy {
	if dial == nil {
		dial = netutil.SSRFSafeDialer(nil)
	}
	return &Proxy{
		dial: dial, log: log, now: time.Now,
		transport: &http.Transport{
			Proxy: nil, DialContext: dial, ForceAttemptHTTP2: false,
			MaxIdleConns: 32, IdleConnTimeout: 90 * time.Second, ResponseHeaderTimeout: time.Minute,
		},
	}
}

// AllowOwn lets a tunnel whose Proxy-Authorization holds a credential
// signer made, not yet expired, dial with own: a run whose person let its
// script read the channel reaches Aiyori's own address. Every other
// request stays with New's dialer, and plain http requests always do.
func (p *Proxy) AllowOwn(own Dialer, signer Signer) *Proxy {
	p.own, p.signer = own, signer
	return p
}

// ServeHTTP tunnels a CONNECT and forwards an absolute http request.
func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		p.tunnel(w, r)
		return
	}
	if r.URL.Scheme != "http" || r.URL.Host == "" {
		http.Error(w, "only absolute http URLs and CONNECT", http.StatusBadRequest)
		return
	}
	out := r.Clone(r.Context())
	out.RequestURI = ""
	for _, h := range []string{"Proxy-Connection", "Proxy-Authorization", "Connection", "Keep-Alive", "Te", "Trailer", "Upgrade"} {
		out.Header.Del(h)
	}
	resp, err := p.transport.RoundTrip(out)
	if err != nil {
		p.refuse(w, r.URL.Host, err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	maps.Copy(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

// tunnel connects to the CONNECT's host and splices both ways.
func (p *Proxy) tunnel(w http.ResponseWriter, r *http.Request) {
	dial := p.dial
	if p.own != nil && p.signer.verifies(r, p.now()) {
		dial = p.own
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	upstream, err := dial(ctx, "tcp", r.Host)
	cancel()
	if err != nil {
		p.refuse(w, r.Host, err)
		return
	}
	defer func() { _ = upstream.Close() }()
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "no tunnel", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
	client, buf, err := hj.Hijack()
	if err != nil {
		return
	}
	defer func() { _ = client.Close() }()
	if n := buf.Reader.Buffered(); n > 0 {
		head, _ := buf.Peek(n)
		if _, err := upstream.Write(head); err != nil {
			return
		}
	}
	splice(client, upstream)
}

// splice copies both ways until one side ends or both idle.
func splice(a, b net.Conn) {
	var wg sync.WaitGroup
	copyIdle := func(dst, src net.Conn) {
		defer wg.Done()
		buf := make([]byte, 32<<10)
		for {
			_ = src.SetReadDeadline(time.Now().Add(idle))
			n, err := src.Read(buf)
			if n > 0 {
				if _, werr := dst.Write(buf[:n]); werr != nil {
					break
				}
			}
			if err != nil {
				break
			}
		}
		// Ending one direction ends the other: both sides close.
		_ = dst.Close()
		_ = src.Close()
	}
	wg.Add(2)
	go copyIdle(a, b)
	go copyIdle(b, a)
	wg.Wait()
}

// refuse answers 403 for an address the guard refused and 502 for a
// connection that failed; the log names the host, never the content.
func (p *Proxy) refuse(w http.ResponseWriter, host string, err error) {
	status := http.StatusBadGateway
	if errors.Is(err, netutil.ErrBlocked) || errors.Is(err, netutil.ErrEgressRefused) ||
		strings.Contains(err.Error(), netutil.ErrBlocked.Error()) || strings.Contains(err.Error(), netutil.ErrEgressRefused.Error()) {
		status = http.StatusForbidden
	}
	p.log.Info("sandbox proxy refused", slog.String("host", host), slog.Int("status", status), slog.Any("error", err))
	http.Error(w, http.StatusText(status), status)
}
