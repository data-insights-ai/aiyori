// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package icap_test

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http/httptest"
	"net/http/httputil"
	"net/textproto"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/modules/scanning/internal/icap"
)

// request is what the fake scanner received.
type request struct {
	line   string
	header textproto.MIMEHeader
	httpOf string
	body   string
}

// scanner is a fake ICAP service on loopback: it reads one request per
// connection, hands it to got, and writes answer.
func scanner(t *testing.T, answer string, got chan<- request, tlsConfig *tls.Config) string {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if tlsConfig != nil {
		ln = tls.NewListener(ln, tlsConfig)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go serve(conn, answer, got)
		}
	}()
	return ln.Addr().String()
}

func serve(conn net.Conn, answer string, got chan<- request) {
	defer func() { _ = conn.Close() }()
	r := bufio.NewReader(conn)
	tp := textproto.NewReader(r)
	line, err := tp.ReadLine()
	if err != nil {
		return
	}
	header, err := tp.ReadMIMEHeader()
	if err != nil {
		return
	}
	var bodyAt int
	for part := range strings.SplitSeq(header.Get("Encapsulated"), ",") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(part), "res-body="); ok {
			bodyAt, _ = strconv.Atoi(v)
		}
	}
	head := make([]byte, bodyAt)
	if _, err := io.ReadFull(r, head); err != nil {
		return
	}
	body, err := io.ReadAll(httputil.NewChunkedReader(r))
	if err != nil {
		return
	}
	got <- request{line: line, header: header, httpOf: string(head), body: string(body)}
	_, _ = io.WriteString(conn, answer)
}

// plain dials without the egress rules, which egress tests itself.
func plain(ctx context.Context, _ bool, host string, port int) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
}

func file(content string) files.ScanFile {
	return files.ScanFile{ID: uuid.NewV7(), Name: "report 1.pdf", ContentType: "application/pdf", Size: int64(len(content)), Body: strings.NewReader(content)}
}

// A 204 is clean, and the scanner got the whole file as the body of a
// response in a RESPMOD request to its service, with its type and name.
func TestA204IsCleanAndTheFileGoesWhole(t *testing.T) {
	got := make(chan request, 1)
	addr := scanner(t, "ICAP/1.0 204 No Content\r\nISTag: \"x\"\r\n\r\n", got, nil)
	content := strings.Repeat("a", 200<<10)
	v, err := icap.New(plain, time.Minute).Scan(t.Context(), "icap://"+addr+"/avscan", file(content))
	if err != nil || v.Infected {
		t.Fatalf("verdict %+v, %v", v, err)
	}
	r := <-got
	if r.line != "RESPMOD icap://"+addr+"/avscan ICAP/1.0" || r.header.Get("Allow") != "204" {
		t.Errorf("request %q, %v", r.line, r.header)
	}
	if !strings.Contains(r.httpOf, "/report%201.pdf HTTP/1.1") || !strings.Contains(r.httpOf, "Content-Type: application/pdf") ||
		!strings.Contains(r.httpOf, "Content-Length: "+strconv.Itoa(len(content))) {
		t.Errorf("encapsulated headers %q", r.httpOf)
	}
	if r.body != content {
		t.Errorf("body of %d bytes, want %d", len(r.body), len(content))
	}
}

// Each vendor's way of naming what it found, and a block page in the
// file's place, is a verdict of infected; the file handed back byte for
// byte is clean.
func TestTheVerdictOfA200(t *testing.T) {
	blockPage := "HTTP/1.1 403 Forbidden\r\nContent-Type: text/html\r\n\r\n"
	echoed := "HTTP/1.1 200 OK\r\nContent-Length: 3\r\n\r\n"
	found := "ICAP/1.0 200 OK\r\nEncapsulated: null-body=0\r\n"
	with := func(page, body string) string {
		return "ICAP/1.0 200 OK\r\nEncapsulated: res-hdr=0, res-body=" + strconv.Itoa(len(page)) + "\r\n\r\n" + page + body
	}
	for name, c := range map[string]struct {
		answer   string
		infected bool
		threat   string
	}{
		"X-Infection-Found":  {found + "X-Infection-Found: Type=0; Resolution=2; Threat=Eicar-Test-Signature;\r\n\r\n", true, "Eicar-Test-Signature"},
		"X-Virus-ID":         {found + "X-Virus-ID: Win.Test.EICAR_HDB-1\r\n\r\n", true, "Win.Test.EICAR_HDB-1"},
		"X-Violations-Found": {found + "X-Violations-Found: 1\r\n\r\n", true, ""},
		"a block page":       {with(blockPage, "0\r\n\r\n"), true, ""},
		"handed back":        {with(echoed, "3\r\nabc\r\n0\r\n\r\n"), false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			addr := scanner(t, c.answer, make(chan request, 1), nil)
			v, err := icap.New(plain, time.Minute).Scan(t.Context(), "icap://"+addr+"/avscan", file("abc"))
			if err != nil || v.Infected != c.infected || v.Threat != c.threat {
				t.Errorf("verdict %+v, %v; want infected %v, threat %q", v, err, c.infected, c.threat)
			}
		})
	}
}

// What is no verdict is an error, so the file waits and is tried again.
// A 200 that hands back a 2xx with another body than the file (cleaned,
// cut, or none) says the scanner changed it without naming a threat.
func TestNoVerdictIsAnError(t *testing.T) {
	echoed := "HTTP/1.1 200 OK\r\nContent-Length: 3\r\n\r\n"
	changed := "ICAP/1.0 200 OK\r\nEncapsulated: res-hdr=0, res-body=" + strconv.Itoa(len(echoed)) + "\r\n\r\n" + echoed
	for name, answer := range map[string]string{
		"a 2xx with another body":     changed + "3\r\nabd\r\n0\r\n\r\n",
		"a 2xx with the body cut":     changed + "2\r\nab\r\n0\r\n\r\n",
		"a 2xx with no body":          "ICAP/1.0 200 OK\r\nEncapsulated: res-hdr=0, null-body=" + strconv.Itoa(len(echoed)) + "\r\n\r\n" + echoed,
		"a 2xx whose body never ends": changed + "3\r\nabc\r\n",
		"a server error":              "ICAP/1.0 500 Server Error\r\n\r\n",
		"a service unknown":           "ICAP/1.0 404 ICAP Service not found\r\n\r\n",
		"no ICAP":                     "HTTP/1.1 200 OK\r\n\r\n",
		"a 200 without its response":  "ICAP/1.0 200 OK\r\nEncapsulated: null-body=0\r\n\r\n",
		"nothing":                     "",
	} {
		t.Run(name, func(t *testing.T) {
			addr := scanner(t, answer, make(chan request, 1), nil)
			_, err := icap.New(plain, time.Minute).Scan(t.Context(), "icap://"+addr+"/avscan", file("abc"))
			if err == nil {
				t.Error("a verdict from no answer")
			}
		})
	}
}

// A scanner that never answers ends with the client's timeout.
func TestASilentScannerTimesOut(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	held := make(chan net.Conn, 1)
	go func() {
		conn, err := ln.Accept()
		if err == nil {
			held <- conn
		}
	}()
	t.Cleanup(func() {
		select {
		case conn := <-held:
			_ = conn.Close()
		default:
		}
	})
	_, err = icap.New(plain, 50*time.Millisecond).Scan(t.Context(), "icap://"+ln.Addr().String()+"/avscan", file("abc"))
	if err == nil {
		t.Error("a verdict from a scanner that said nothing")
	}
}

// icaps speaks TLS and checks the scanner's certificate.
func TestIcapsSpeaksTLS(t *testing.T) {
	srv := httptest.NewUnstartedServer(nil)
	srv.StartTLS()
	t.Cleanup(srv.Close)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	got := make(chan request, 1)
	addr := scanner(t, "ICAP/1.0 204 No Content\r\n\r\n", got, srv.TLS)
	_, port, _ := net.SplitHostPort(addr)
	v, err := icap.New(plain, time.Minute, icap.WithRoots(roots)).Scan(t.Context(), "icaps://127.0.0.1:"+port+"/avscan", file("abc"))
	if err != nil || v.Infected {
		t.Fatalf("verdict %+v, %v", v, err)
	}
	if r := <-got; r.body != "abc" {
		t.Errorf("body %q", r.body)
	}
	if _, err := icap.New(plain, time.Minute).Scan(t.Context(), "icaps://127.0.0.1:"+port+"/avscan", file("abc")); err == nil {
		t.Error("an untrusted certificate was taken")
	}
}

// The dialer gets the default ports, and whether the client wraps TLS.
func TestTheDefaultPorts(t *testing.T) {
	for raw, want := range map[string]struct {
		secure bool
		port   int
	}{
		"icap://scanner.internal/avscan":          {false, 1344},
		"icaps://scanner.example.com/avscan":      {true, 11344},
		"icap://scanner.internal:9999/srv_clamav": {false, 9999},
	} {
		var secure bool
		var port int
		refused := errors.New("refused")
		dial := func(_ context.Context, s bool, _ string, p int) (net.Conn, error) {
			secure, port = s, p
			return nil, refused
		}
		_, err := icap.New(dial, time.Minute).Scan(t.Context(), raw, file("abc"))
		if !errors.Is(err, refused) || secure != want.secure || port != want.port {
			t.Errorf("%s: secure %v, port %d, %v", raw, secure, port, err)
		}
	}
}

// eager is a fake scanner that answers once it read the request's
// headers, as c-icap does with SendPercentData, and reads no more of the
// file until the test ends.
func eager(t *testing.T, answer string) string {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	t.Cleanup(func() {
		close(done)
		_ = ln.Close()
	})
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		tp := textproto.NewReader(bufio.NewReader(conn))
		if _, err := tp.ReadLine(); err != nil {
			return
		}
		if _, err := tp.ReadMIMEHeader(); err != nil {
			return
		}
		_, _ = io.WriteString(conn, answer)
		<-done
	}()
	return ln.Addr().String()
}

// A scanner that answers before it has the whole file neither stalls the
// scan until the timeout nor passes the file: only a threat it names then
// counts.
func TestAnAnswerBeforeTheWholeFile(t *testing.T) {
	big := strings.Repeat("a", 16<<20)
	addr := eager(t, "ICAP/1.0 204 No Content\r\n\r\n")
	_, err := icap.New(plain, time.Minute).Scan(t.Context(), "icap://"+addr+"/avscan", file(big))
	if !errors.Is(err, icap.ErrEarlyAnswer) {
		t.Errorf("a 204 before the whole file: %v", err)
	}
	addr = eager(t, "ICAP/1.0 200 OK\r\nEncapsulated: null-body=0\r\nX-Infection-Found: Type=0; Resolution=2; Threat=Eicar-Test-Signature;\r\n\r\n")
	v, err := icap.New(plain, time.Minute).Scan(t.Context(), "icap://"+addr+"/avscan", file(big))
	if err != nil || !v.Infected || v.Threat != "Eicar-Test-Signature" {
		t.Errorf("a threat named early: %+v, %v", v, err)
	}
}

// writerTellsFirst puts the writer's report on its channel before the
// reader looks for it.
func writerTellsFirst() icap.Hooks {
	told := make(chan struct{})
	return icap.Hooks{Told: func() { close(told) }, Read: func() { <-told }}
}

// readerStopsFirst holds the writer's report until the reader has looked,
// found none, and waits for it.
func readerStopsFirst() icap.Hooks {
	waiting := make(chan struct{})
	return icap.Hooks{Sent: func() { <-waiting }, Waiting: func() { close(waiting) }}
}

// A writer that sent the whole file but tells so only after the answer
// was read still counts as having sent it: the verdict stands.
func TestAWriterThatTellsLateSentTheFile(t *testing.T) {
	t.Cleanup(icap.SetHooks(readerStopsFirst()))
	addr := scanner(t, "ICAP/1.0 204 No Content\r\n\r\n", make(chan request, 1), nil)
	v, err := icap.New(plain, time.Minute).Scan(t.Context(), "icap://"+addr+"/avscan", file("abc"))
	if err != nil || v.Infected {
		t.Errorf("verdict %+v, %v", v, err)
	}
}

// A file that cannot be read to its end stops the exchange at once, not
// after the timeout, and gives no verdict. Its failure is the error
// whether the writer reports it before or after the reader stops.
func TestAFileThatFailsMidwayStopsTheExchange(t *testing.T) {
	for name, hooks := range map[string]func() icap.Hooks{
		"the writer tells first": writerTellsFirst,
		"the reader stops first": readerStopsFirst,
	} {
		t.Run(name, func(t *testing.T) {
			t.Cleanup(icap.SetHooks(hooks()))
			addr := scanner(t, "ICAP/1.0 204 No Content\r\n\r\n", make(chan request, 1), nil)
			f := file("abc")
			f.Body = io.MultiReader(strings.NewReader("ab"), iotest.ErrReader(errors.New("storage went away")))
			_, err := icap.New(plain, time.Hour).Scan(t.Context(), "icap://"+addr+"/avscan", f)
			if err == nil || !strings.Contains(err.Error(), "storage went away") {
				t.Errorf("a file read halfway: %v", err)
			}
		})
	}
}
