// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package egress is Aiyori's way out besides the model providers:
// rho-kit's egress clients (security/netutil.NewEgressClient), whose
// dialer checks every address at connect time, after DNS, so neither a
// redirect nor DNS rebinding reaches a private network
// (docs/adr/0013-egress.md). It sends the webhooks', commands' and shares' signed
// requests and fetches the files webhooks name, and gives single sign-on,
// the connectors, the meeting tools, Google, the GIF search, the dictation's
// speech-to-text service, web push and the link previews their clients,
// and fetches sign-on pictures. Each role builds one Client and passes it
// to each.
package egress

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/bds421/rho-kit/resilience/v2/circuitbreaker"
	"github.com/bds421/rho-kit/security/v2/netutil"
)

// Limits of one outside call.
const (
	// RequestTimeout bounds a webhook or command call, answer included.
	RequestTimeout = 10 * time.Second
	// MaxAnswer is how much of an answer is read.
	MaxAnswer = 64 << 10
	// fetchTimeout bounds the download of a file an incoming webhook
	// names, as an upload is bounded; the request's context is tighter.
	fetchTimeout = 5 * time.Minute
	// maxPrivilegedAnswer bounds a discovery document, key set or token
	// answer.
	maxPrivilegedAnswer = 256 << 10
	// connectorTimeout bounds one request to a connector's MCP server or
	// its authorization server; maxConnectorAnswer one answer, a skill's
	// file of up to 2 MiB in base64 included.
	connectorTimeout   = 30 * time.Second
	maxConnectorAnswer = 4 << 20
	// meetingTimeout bounds one request to a meeting tool, a transcript's
	// download included; maxMeetingAnswer one answer, a transcript of a
	// day-long meeting included.
	meetingTimeout   = 30 * time.Second
	maxMeetingAnswer = 4 << 20
	// previewTimeout bounds the fetch of a link preview, its redirects
	// included; maxPreviewRedirects lets a shortener or a canonical address
	// lead to the page, each hop checked as the first.
	previewTimeout      = 5 * time.Second
	maxPreviewRedirects = 3
	// gifSearchTimeout and maxGifSearchAnswer bound a GIF search (24 results
	// with their renditions); gifMediaTimeout one image passed on.
	gifSearchTimeout   = 10 * time.Second
	maxGifSearchAnswer = 1 << 20
	gifMediaTimeout    = 20 * time.Second
	// MaxGifImage bounds one GIF image passed on to a reader; GIPHY's
	// renditions 200 pixels high stay far below it.
	MaxGifImage = 8 << 20
	// webTimeout bounds the fetch of a page an assistant reads (docs/explanation/agent-tools.md#the-workspace),
	// maxWebAnswer the page.
	webTimeout   = 20 * time.Second
	maxWebAnswer = 5 << 20
	// searchTimeout and maxSearchAnswer bound one search of the backend
	// the operator configured (AI_WEB_SEARCH_URL, docs/explanation/agent-tools.md#the-workspace).
	searchTimeout   = 10 * time.Second
	maxSearchAnswer = 1 << 20
	// maxTranscriptAnswer bounds a speech-to-text service's answer: the
	// text of a recording of two minutes and its JSON are far below it.
	maxTranscriptAnswer = 256 << 10
	// pushTimeout bounds one web push; maxPushAnswer is the most of a push
	// service's answer read.
	pushTimeout   = 10 * time.Second
	maxPushAnswer = 4 << 10
)

// AllowedHost answers whether a host and port are listed for internal
// receivers; identity's list of internal hosts is the one
// (internal/identity/hosts). It is asked for every request and redirect,
// so a change to the list holds at once.
type AllowedHost = netutil.HostAllowed

// Client sends and fetches under the egress rules. public reaches public
// addresses only, over https; internal also reaches the listed hosts on
// private networks and is used only for integrations an admin created
// (Request.Internal); fetch is public with a download's time.
type Client struct {
	public, internal, fetch, privileged, connectors, meetings, previews *http.Client
	// refusals pauses a receiver whose address the guard refuses, as
	// receiverBreaker pauses one that does not answer (refusalBreaker).
	refusals *circuitbreaker.Keyed
	// gifSearch and gifMedia reach the GIF provider: public https only.
	gifSearch, gifMedia *http.Client
	// web reaches the pages assistants read: public https only.
	web *http.Client
	// push reaches the browsers' push services: public https only.
	push *http.Client
	// pictures fetches sign-on pictures: public https only, no redirect.
	pictures *http.Client
	// documents fetches OAuth client metadata: public https only, no
	// redirect.
	documents *http.Client
	// allowed is the list of internal hosts, for clients built later
	// with a setting of their own (Transcriptions).
	allowed AllowedHost
	// with builds a client under the guard with the options of New, dial
	// a guarded dialer.
	with func(opts ...netutil.EgressOption) *http.Client
	dial func(opts ...netutil.EgressOption) func(ctx context.Context, network, addr string) (net.Conn, error)
}

type settings struct {
	common []netutil.EgressOption
	// slow is the receiver breaker's Slow (receiverSlow).
	slow time.Duration
}

// Option changes a Client; tests use them.
type Option func(*settings)

// WithAnyAddress lets every client reach a test server on loopback, so
// tests of what a client does with an answer need no public host.
func WithAnyAddress() Option {
	return func(s *settings) {
		s.common = append(s.common, netutil.WithEgressNetworks(netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")))
	}
}

// WithRoots trusts a test server's certificate.
func WithRoots(roots *x509.CertPool) Option {
	return func(s *settings) { s.common = append(s.common, netutil.WithEgressRootCAs(roots)) }
}

// New returns the clients; every connection passes the guard.
func New(allowed AllowedHost, opts ...Option) *Client {
	s := settings{slow: receiverSlow}
	for _, opt := range opts {
		opt(&s)
	}
	with := func(opts ...netutil.EgressOption) *http.Client {
		return netutil.NewEgressClient(append(append([]netutil.EgressOption(nil), s.common...), opts...)...)
	}
	// The signature and a bearer token are for the integration's own host,
	// public or listed; another host a redirect leads to gets neither (Go
	// keeps Authorization on a redirect to a subdomain). Send pauses a
	// receiver that is down (receiverBreaker).
	call := []netutil.EgressOption{netutil.WithEgressTimeout(RequestTimeout), netutil.WithEgressUserAgent("Aiyori-Integrations/1"),
		netutil.WithEgressStripOnRedirect("X-Aiyori-", "Authorization"), receiverBreaker(s.slow)}
	return &Client{
		public:   with(call...),
		internal: with(append(call, netutil.WithEgressHosts(allowed))...),
		fetch:    with(netutil.WithEgressTimeout(fetchTimeout), netutil.WithEgressUserAgent("Aiyori-Integrations/1")),
		privileged: with(netutil.WithEgressHosts(allowed), netutil.WithEgressTimeout(RequestTimeout),
			netutil.WithEgressMaxResponse(maxPrivilegedAnswer), netutil.WithEgressUserAgent("Aiyori/1")),
		connectors: with(netutil.WithEgressTimeout(connectorTimeout), netutil.WithEgressMaxResponse(maxConnectorAnswer),
			netutil.WithEgressUserAgent("Aiyori/1")),
		meetings: with(netutil.WithEgressTimeout(meetingTimeout), netutil.WithEgressMaxResponse(maxMeetingAnswer),
			netutil.WithEgressUserAgent("Aiyori/1")),
		// A page sees what fetched it, so a preview names itself.
		previews: with(netutil.WithEgressMaxRedirects(maxPreviewRedirects), netutil.WithEgressTimeout(previewTimeout),
			netutil.WithEgressUserAgent("Aiyori-LinkPreview/1")),
		gifSearch: with(netutil.WithEgressTimeout(gifSearchTimeout), netutil.WithEgressMaxResponse(maxGifSearchAnswer),
			netutil.WithEgressUserAgent("Aiyori/1")),
		gifMedia: with(netutil.WithEgressTimeout(gifMediaTimeout), netutil.WithEgressMaxResponse(MaxGifImage),
			netutil.WithEgressUserAgent("Aiyori/1")),
		web: with(netutil.WithEgressMaxRedirects(3), netutil.WithEgressTimeout(webTimeout), netutil.WithEgressMaxResponse(maxWebAnswer),
			netutil.WithEgressUserAgent("Aiyori-Assistant/1")),
		push: with(netutil.WithEgressMaxRedirects(0), netutil.WithEgressTimeout(pushTimeout), netutil.WithEgressMaxResponse(maxPushAnswer),
			netutil.WithEgressUserAgent("Aiyori/1")),
		pictures: with(netutil.WithEgressMaxRedirects(0), netutil.WithEgressTimeout(pictureTimeout), netutil.WithEgressMaxResponse(maxPicture),
			netutil.WithEgressUserAgent("Aiyori/1")),
		documents: with(netutil.WithEgressMaxRedirects(0), netutil.WithEgressTimeout(documentTimeout), netutil.WithEgressMaxResponse(MaxDocument),
			netutil.WithEgressUserAgent("Aiyori/1")),
		with: with,
		dial: func(opts ...netutil.EgressOption) func(ctx context.Context, network, addr string) (net.Conn, error) {
			return netutil.EgressDialer(append(append([]netutil.EgressOption(nil), s.common...), opts...)...)
		},
		allowed:  allowed,
		refusals: refusalBreaker(),
	}
}

// Privileged is an http.Client for outside calls an admin configured that
// are no integration's own, such as an OpenID Connect provider's
// discovery, keys and tokens and a SAML identity provider's metadata
// (docs/explanation/sign-on.md). It
// follows the rules of an admin's integration: public https addresses,
// and a listed host and port on a private network, over http too; an
// answer over maxPrivilegedAnswer fails, and a call has RequestTimeout.
func (c *Client) Privileged() *http.Client { return c.privileged }

// Connectors is an http.Client for the assistants' connectors: their MCP
// servers and authorization servers (docs/explanation/agent-tools.md). It reaches public https
// addresses only, never a listed internal host: the authorization server
// a connector names is the server's choice, not an admin's.
func (c *Client) Connectors() *http.Client { return c.connectors }

// Meetings is an http.Client for the meeting tools: their OAuth
// endpoints and APIs, public https addresses only, never a listed
// internal host; an answer over maxMeetingAnswer fails.
func (c *Client) Meetings() *http.Client { return c.meetings }

// Previews is an http.Client for the pages of link previews (the previews
// module): public https addresses only, never a listed host, at most
// maxPreviewRedirects redirects, all within previewTimeout.
func (c *Client) Previews() *http.Client { return c.previews }

// GifSearch and GifMedia are the http.Clients of the GIF search (the gifs
// module): public https only; a search answer over maxGifSearchAnswer and
// an image over MaxGifImage fail.
func (c *Client) GifSearch() *http.Client { return c.gifSearch }

// GifMedia is the client of the GIF images, see GifSearch.
func (c *Client) GifMedia() *http.Client { return c.gifMedia }

// Web is an http.Client for the pages assistants read (web_fetch,
// docs/explanation/agent-tools.md#the-workspace): public https addresses
// only, never a listed host, at most three
// redirects; a page over maxWebAnswer fails, a fetch has webTimeout.
func (c *Client) Web() *http.Client { return c.web }

// WebPush is an http.Client for web push (the delivery module): a push
// service is a public https host, which a push follows no redirect to
// leave; a push has pushTimeout and reads at most maxPushAnswer.
func (c *Client) WebPush() *http.Client { return c.push }

func (c *Client) client(internal bool) *http.Client {
	if internal {
		return c.internal
	}
	return c.public
}

// Blocked marks a refusal of the guard as ErrBlocked; an adapter that
// calls through one of the clients itself wraps its errors with it.
func Blocked(err error) error {
	if errors.Is(err, netutil.ErrEgressRefused) {
		return fmt.Errorf("%w: %w", ErrBlocked, err)
	}
	return err
}

// Search is an http.Client for the web search backend the operator
// configured (AI_WEB_SEARCH_URL, docs/explanation/agent-tools.md#the-workspace): it reaches public addresses
// and, as a listed host, that one host and port on a private network,
// over http too; it follows no redirect, which could lead elsewhere, and
// a search has searchTimeout and reads at most maxSearchAnswer.
func (c *Client) Search(host string, port int) *http.Client {
	only := func(_ context.Context, h string, p int) (bool, error) {
		return strings.EqualFold(h, host) && p == port, nil
	}
	return c.with(netutil.WithEgressHosts(only), netutil.WithEgressMaxRedirects(0), netutil.WithEgressTimeout(searchTimeout),
		netutil.WithEgressMaxResponse(maxSearchAnswer), netutil.WithEgressUserAgent("Aiyori-Assistant/1"))
}

// Transcriptions is an http.Client for the speech-to-text service an
// admin configured (the dictation module): public https addresses and,
// as for an admin's integration, a listed host on a private network over
// http too, where a service of one's own (whisper.cpp) runs. It follows
// no redirect, which would carry the recording elsewhere; a call has
// timeout (DICTATION_TIMEOUT) and reads at most maxTranscriptAnswer.
func (c *Client) Transcriptions(timeout time.Duration) *http.Client {
	return c.with(netutil.WithEgressHosts(c.allowed), netutil.WithEgressMaxRedirects(0), netutil.WithEgressTimeout(timeout),
		netutil.WithEgressMaxResponse(maxTranscriptAnswer), netutil.WithEgressUserAgent("Aiyori/1"))
}

// Google is an http.Client for Google's APIs (the google module, and
// Meet through it): public https addresses only, never a listed internal
// host. The google module names its bounds, since only it knows the
// largest answer it reads (a mail thread or file of its own limits) and
// how long such a download may take: a call has timeout and reads at most
// maxAnswer.
func (c *Client) Google(timeout time.Duration, maxAnswer int64) *http.Client {
	return c.with(netutil.WithEgressTimeout(timeout), netutil.WithEgressMaxResponse(maxAnswer), netutil.WithEgressUserAgent("Aiyori/1"))
}

// scannerDialTimeout bounds one connection to the malware scanner.
const scannerDialTimeout = 5 * time.Second

// Scanner dials the malware scanner an admin set up (the scanning
// module's ICAP client). ICAP is no HTTP, so the client speaks it on a
// connection of its own, which this dialer opens under the guard: as for
// an admin's integration, a public address, or a listed host and port on
// a private network; metadata addresses never. secure says the client
// wraps the connection in TLS (icaps); without it only a listed host is
// reached, as plain http only to one, so a file never crosses the
// internet in the clear.
func (c *Client) Scanner() func(ctx context.Context, secure bool, host string, port int) (net.Conn, error) {
	dial := c.dial(netutil.WithEgressHosts(c.allowed), netutil.WithEgressDialTimeout(scannerDialTimeout))
	return func(ctx context.Context, secure bool, host string, port int) (net.Conn, error) {
		if !secure {
			listed, err := c.allowed(ctx, strings.ToLower(host), port)
			if err != nil {
				return nil, err
			}
			if !listed {
				return nil, fmt.Errorf("%w: icap without TLS reaches only a listed internal host", ErrBlocked)
			}
		}
		conn, err := dial(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		return conn, Blocked(err)
	}
}
