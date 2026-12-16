// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package icap is the scanning module's malware scanner (scanning.Scanner):
// an ICAP client (RFC 3507), the protocol of the antivirus gateways of
// most vendors and of ClamAV behind c-icap. It sends the file as the body
// of an HTTP response in a RESPMOD request, on a connection the egress
// rules opened (egress.Client.Scanner), with TLS for icaps.
//
// The verdict: 204 is clean. A 200 that names an infection
// (X-Infection-Found, X-Virus-ID, X-Violations-Found) is infected, and so
// is a 200 whose encapsulated response is no 2xx (the block page a gateway
// puts in the file's place). As the request allows 204, a 200 with a 2xx
// means the scanner changed something: it is clean only when the body it
// hands back is the file, byte for byte; otherwise it is no verdict and the
// file waits (fail closed). Any other status is no verdict.
package icap

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/modules/scanning"
)

// The default ports of icap and icaps.
const (
	defaultPort       = 1344
	defaultSecurePort = 11344
)

// The answer's bounds: what is read of the ICAP and the encapsulated
// headers. The body that may follow is never read.
const (
	maxAnswer = 64 << 10
	// A body handed back may come in chunks of any size: their framing is
	// allowed up to the file's size again.
	echoFactor    = 2
	maxHeaderPart = 32 << 10
	chunk         = 64 << 10
)

// Dialer opens a connection to the scanner under the egress rules;
// secure says the client wraps it in TLS.
type Dialer func(ctx context.Context, secure bool, host string, port int) (net.Conn, error)

// Client is scanning.Scanner over ICAP.
type Client struct {
	dial    Dialer
	timeout time.Duration
	roots   *x509.CertPool
}

// Option changes a Client; tests use it.
type Option func(*Client)

// WithRoots trusts a test scanner's certificate for icaps.
func WithRoots(roots *x509.CertPool) Option { return func(c *Client) { c.roots = roots } }

// New returns the client on dial; one scan, upload and answer, takes at
// most timeout.
func New(dial Dialer, timeout time.Duration, opts ...Option) *Client {
	c := &Client{dial: dial, timeout: timeout}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

var _ scanning.Scanner = (*Client)(nil)

// Scan implements scanning.Scanner. An error names the status or the
// step that failed, never the address, which may carry what the admins
// keep to themselves.
func (c *Client) Scan(ctx context.Context, raw string, f files.ScanFile) (files.Verdict, error) {
	target, err := parse(raw)
	if err != nil {
		return files.Verdict{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	conn, err := c.connect(ctx, target)
	if err != nil {
		return files.Verdict{}, err
	}
	defer func() { _ = conn.Close() }() // one request per connection
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return files.Verdict{}, fmt.Errorf("icap: %w", err)
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()
	return exchange(conn, target, f)
}

// errEarlyAnswer: the scanner answered before it had the whole file.
var errEarlyAnswer = errors.New("the scanner answered before it had the whole file")

// errReadFile: the file could not be read to its end. It is the writer's
// own failure and wins over an answer that came meanwhile.
var errReadFile = errors.New("read the file")

// hooks run in tests to order the writer and the reader: sent when the
// writer has finished but not told, told once its report is on the
// channel, read when the reader has its answer, and waiting when
// writerResult has found no report and waits for one.
type exchangeHooks struct{ sent, told, read, waiting func() }

var hooks exchangeHooks

// run calls a hook that a test set.
func run(hook func()) {
	if hook != nil {
		hook()
	}
}

// exchange sends the file while it reads the answer, as a scanner may
// answer before it has the whole file (c-icap's SendPercentData), and
// would otherwise wait for a reader that never comes until the timeout.
// A clean answer (a 204, or the file handed back unchanged) counts only
// when the writer wrote the whole file: one cut short says nothing of
// the rest. An answer that names an infection counts at any point. A
// writer still busy after the answer stops on the deadline and fails.
func exchange(conn net.Conn, t target, f files.ScanFile) (files.Verdict, error) {
	sum := sha256.New()
	f.Body = io.TeeReader(f.Body, sum)
	// One copy for the exchange: its writer may outlive it.
	h := hooks
	sending := make(chan error, 1)
	go func() {
		err := send(conn, t, f)
		if err != nil {
			// The reader stops at once: no answer comes for a file not sent.
			_ = conn.SetDeadline(time.Now())
		}
		run(h.sent)
		sending <- err
		run(h.told)
	}()
	a, err := read(bufio.NewReader(io.LimitReader(conn, maxAnswer+echoFactor*f.Size)))
	run(h.read)
	sent := writerResult(conn, sending, h.waiting)
	switch {
	case sent != nil && err == nil && a.verdict.Infected:
		return a.verdict, nil
	case sent != nil:
		return files.Verdict{}, fmt.Errorf("icap: send the file: %w", sent)
	case err != nil:
		return files.Verdict{}, err
	case a.echo != nil && (a.echo.size != f.Size || !bytes.Equal(a.echo.sum, sum.Sum(nil))):
		return files.Verdict{}, errors.New("icap: the scanner changed the file without naming a threat")
	}
	return a.verdict, nil
}

// writerResult is how the writer ended once the reader has stopped. The
// writer may be done and not have told yet; one still writing stops on
// the deadline and fails. A file it could not read is its own failure,
// whichever of the two reported first.
func writerResult(conn net.Conn, sending <-chan error, waiting func()) error {
	select {
	case sent := <-sending:
		return sent
	default:
	}
	run(waiting)
	_ = conn.SetDeadline(time.Now())
	sent := <-sending
	if sent != nil && !errors.Is(sent, errReadFile) {
		return errEarlyAnswer
	}
	return sent
}

// target is a parsed scanner address.
type target struct {
	secure bool
	host   string
	port   int
	uri    string
}

func parse(raw string) (target, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "icap" && u.Scheme != "icaps") || u.Hostname() == "" {
		return target{}, errors.New("icap: the address is no icap:// or icaps:// one")
	}
	t := target{secure: u.Scheme == "icaps", host: u.Hostname(), port: defaultPort}
	if t.secure {
		t.port = defaultSecurePort
	}
	if p := u.Port(); p != "" {
		if t.port, err = strconv.Atoi(p); err != nil {
			return target{}, errors.New("icap: the port is no number")
		}
	}
	// The request line names the service as icap:// whether or not TLS
	// carries it (RFC 3507 knows no icaps).
	t.uri = "icap://" + net.JoinHostPort(t.host, strconv.Itoa(t.port)) + u.EscapedPath()
	return t, nil
}

// connect dials the scanner and, for icaps, shakes hands under TLS.
func (c *Client) connect(ctx context.Context, t target) (net.Conn, error) {
	conn, err := c.dial(ctx, t.secure, t.host, t.port)
	if err != nil {
		return nil, fmt.Errorf("icap: connect: %w", withoutAddress(err))
	}
	if !t.secure {
		return conn, nil
	}
	secured := tls.Client(conn, &tls.Config{ServerName: t.host, MinVersion: tls.VersionTLS12, RootCAs: c.roots})
	if err := secured.HandshakeContext(ctx); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("icap: tls: %w", err)
	}
	return secured, nil
}

// withoutAddress drops the address from a dial error.
func withoutAddress(err error) error {
	if op, ok := errors.AsType[*net.OpError](err); ok {
		return fmt.Errorf("%s: %w", op.Op, op.Err)
	}
	return err
}

// send writes the RESPMOD request: the encapsulated request names the
// file (some scanners judge by its extension), the encapsulated response
// carries its type and length and the file, chunked.
func send(w io.Writer, t target, f files.ScanFile) error {
	reqHdr := "GET /" + url.PathEscape(f.ID.String()) + "/" + url.PathEscape(f.Name) + " HTTP/1.1\r\nHost: aiyori\r\n\r\n"
	resHdr := "HTTP/1.1 200 OK\r\nContent-Type: " + safeHeader(f.ContentType) + "\r\nContent-Length: " +
		strconv.FormatInt(f.Size, 10) + "\r\n\r\n"
	head := "RESPMOD " + t.uri + " ICAP/1.0\r\n" +
		"Host: " + t.host + "\r\n" +
		"User-Agent: Aiyori/1\r\n" +
		"Allow: 204\r\n" +
		"Connection: close\r\n" +
		"Encapsulated: req-hdr=0, res-hdr=" + strconv.Itoa(len(reqHdr)) + ", res-body=" + strconv.Itoa(len(reqHdr)+len(resHdr)) + "\r\n" +
		"\r\n" + reqHdr + resHdr
	bw := bufio.NewWriterSize(w, chunk+16)
	if _, err := bw.WriteString(head); err != nil {
		return err
	}
	buf := make([]byte, chunk)
	for {
		n, err := f.Body.Read(buf)
		if n > 0 {
			if _, werr := fmt.Fprintf(bw, "%x\r\n%s\r\n", n, buf[:n]); werr != nil {
				return werr
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("%w: %w", errReadFile, err)
		}
	}
	if _, err := bw.WriteString("0\r\n\r\n"); err != nil {
		return err
	}
	return bw.Flush()
}

// safeHeader keeps a header value on its line.
func safeHeader(v string) string {
	if v == "" || strings.ContainsAny(v, "\r\n") {
		return "application/octet-stream"
	}
	return v
}
