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
	"net/http/httputil"
	"net/textproto"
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

// exchange sends the file while it reads the answer, as a scanner may
// answer before it has the whole file (c-icap's SendPercentData), and
// would otherwise wait for a reader that never comes until the timeout.
// An answer before the whole file was sent counts only when it names an
// infection: a 204 or the file handed back then would say nothing of the
// rest. The answer stops the writer.
func exchange(conn net.Conn, t target, f files.ScanFile) (files.Verdict, error) {
	sum := sha256.New()
	f.Body = io.TeeReader(f.Body, sum)
	sending := make(chan error, 1)
	go func() { sending <- send(conn, t, f) }()
	a, err := read(bufio.NewReader(io.LimitReader(conn, maxAnswer+echoFactor*f.Size)))
	var sent error
	select {
	case sent = <-sending:
	default:
		_ = conn.SetDeadline(time.Now()) // the writer stops on it
		<-sending
		sent = errors.New("the scanner answered before it had the whole file")
	}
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
			return fmt.Errorf("read the file: %w", err)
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

// fingerprint is a body's length and SHA-256, to know a body handed
// back as the file that was sent.
type fingerprint struct {
	size int64
	sum  []byte
}

// answer is the scanner's verdict and, for a 2xx it handed back, the
// fingerprint of the body, which is clean only as the file sent.
type answer struct {
	verdict files.Verdict
	echo    *fingerprint
}

// read reads the scanner's answer up to its verdict.
func read(r *bufio.Reader) (answer, error) {
	tp := textproto.NewReader(r)
	for {
		line, err := tp.ReadLine()
		if err != nil {
			return answer{}, fmt.Errorf("icap: read the answer: %w", err)
		}
		status, err := statusOf(line, "ICAP/1.0 ")
		if err != nil {
			return answer{}, err
		}
		header, err := tp.ReadMIMEHeader()
		if err != nil {
			return answer{}, fmt.Errorf("icap: read the answer's headers: %w", err)
		}
		switch status {
		case 100:
			continue // no preview was asked for; a scanner that says so anyway says more
		case 204:
			return answer{}, nil
		case 200:
			if threat, found := infection(header); found {
				return answer{verdict: files.Verdict{Infected: true, Threat: threat}}, nil
			}
			return encapsulated(r, header.Get("Encapsulated"))
		}
		return answer{}, fmt.Errorf("icap: status %d", status)
	}
}

// statusOf is the status of a status line of the protocol prefix.
func statusOf(line, prefix string) (int, error) {
	rest, ok := strings.CutPrefix(line, prefix)
	if !ok || len(rest) < 3 {
		return 0, errors.New("icap: the answer is no ICAP/1.0 one")
	}
	status, err := strconv.Atoi(rest[:3])
	if err != nil {
		return 0, errors.New("icap: the answer has no status")
	}
	return status, nil
}

// infection is what a scanner names in the headers vendors use:
// X-Infection-Found ("Type=0; Resolution=2; Threat=Eicar;"), X-Virus-ID
// and X-Violations-Found.
func infection(h textproto.MIMEHeader) (string, bool) {
	if v := h.Get("X-Infection-Found"); v != "" {
		for part := range strings.SplitSeq(v, ";") {
			if name, ok := strings.CutPrefix(strings.TrimSpace(part), "Threat="); ok {
				return strings.TrimSpace(name), true
			}
		}
		return "", true
	}
	if v := h.Get("X-Virus-ID"); v != "" {
		return strings.TrimSpace(v), true
	}
	if v := h.Get("X-Violations-Found"); v != "" {
		return "", true
	}
	return "", false
}

// encapsulated judges the HTTP response a 200 carries: one that is no
// 2xx is the page a scanner puts in a blocked file's place; a 2xx is clean
// only with the file handed back unchanged, which exchange checks by the
// fingerprint of the body that follows. An answer without one is no
// verdict.
func encapsulated(r *bufio.Reader, header string) (answer, error) {
	start, end, bodyAt, err := responseHeaders(header)
	if err != nil {
		return answer{}, err
	}
	part := make([]byte, end)
	if _, err := io.ReadFull(r, part); err != nil {
		return answer{}, fmt.Errorf("icap: read the encapsulated response: %w", err)
	}
	line, _, _ := strings.Cut(string(part[start:]), "\r\n")
	fields := strings.Fields(line)
	if len(fields) < 2 || !strings.HasPrefix(fields[0], "HTTP/") {
		return answer{}, errors.New("icap: the encapsulated response has no status")
	}
	status, err := strconv.Atoi(fields[1])
	if err != nil {
		return answer{}, errors.New("icap: the encapsulated response has no status")
	}
	if status < 200 || status > 299 {
		return answer{verdict: files.Verdict{Infected: true}}, nil
	}
	if !bodyAt {
		return answer{}, errors.New("icap: the scanner changed the file without naming a threat")
	}
	sum := sha256.New()
	n, err := io.Copy(sum, httputil.NewChunkedReader(r))
	if err != nil {
		return answer{}, fmt.Errorf("icap: read the body handed back: %w", err)
	}
	return answer{echo: &fingerprint{size: n, sum: sum.Sum(nil)}}, nil
}

// responseHeaders is where the encapsulated response's headers start and
// end, by the Encapsulated header (res-hdr=0, res-body=123): the next
// section after res-hdr ends them. body says a res-body follows them.
func responseHeaders(header string) (start, end int, body bool, err error) {
	offsets := map[string]int{}
	for part := range strings.SplitSeq(header, ",") {
		name, value, ok := strings.Cut(strings.TrimSpace(part), "=")
		n, err := strconv.Atoi(value)
		if !ok || err != nil || n < 0 {
			return 0, 0, false, errors.New("icap: the Encapsulated header is malformed")
		}
		offsets[name] = n
	}
	start, ok := offsets["res-hdr"]
	if !ok {
		return 0, 0, false, errors.New("icap: a 200 without an encapsulated response")
	}
	end = -1
	for name, n := range offsets {
		if name != "res-hdr" && n > start && (end < 0 || n < end) {
			end = n
		}
	}
	if end < 0 || end > maxHeaderPart {
		return 0, 0, false, errors.New("icap: the encapsulated response has no end")
	}
	at, body := offsets["res-body"]
	return start, end, body && at == end, nil
}
