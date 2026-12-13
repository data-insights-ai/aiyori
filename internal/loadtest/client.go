// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package loadtest

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// cookieName is the session cookie (identity's httpapi.CookieName); the
// load test knows the API only, as a browser does.
const cookieName = "__Host-aiyori_session"

// maxAnswer bounds what is read of one answer.
const maxAnswer = 4 << 20

// patience is how long a setup call waits out rate limits (429) before it
// gives up.
const patience = 10 * time.Minute

// client calls the API at origin as the web app does, with a person's
// session cookie and the page's Origin, and records every request.
type client struct {
	http   *http.Client
	origin string
	rec    *Recorder
}

// call is one request: body is JSON, out gets the JSON answer when not
// nil, cookies the cookies it sets. A patient call (setup) waits out the
// rate limits; the simulation's are counted as failures, as a browser's
// would fail.
type call struct {
	op, method, path string
	body, out        any
	session          string
	patient          bool
	cookies          *[]*http.Cookie
}

// statusError is an answer of 400 or more.
type statusError struct {
	call   string
	status int
	body   string
}

func (e *statusError) Error() string {
	return fmt.Sprintf("%s: %d: %s", e.call, e.status, e.body)
}

// statusOf is the status of err's answer, 0 for none.
func statusOf(err error) int {
	if se, ok := errors.AsType[*statusError](err); ok {
		return se.status
	}
	return 0
}

func (c *client) do(ctx context.Context, cl call) error {
	deadline := time.Now().Add(patience)
	for {
		err := c.once(ctx, cl)
		limited, ok := errors.AsType[*retryAfter](err)
		if !cl.patient || !ok || time.Now().After(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(limited.wait):
		}
	}
}

// retryAfter is a 429 with how long to wait.
type retryAfter struct {
	*statusError
	wait time.Duration
}

func (c *client) once(ctx context.Context, cl call) error {
	name := cl.method + " " + cl.path
	var body io.Reader
	if cl.body != nil {
		data, err := json.Marshal(cl.body)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, cl.method, c.origin+"/api/v1"+cl.path, body)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	req.Header.Set("Origin", c.origin)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cl.session != "" {
		req.Header.Set("Cookie", cookieName+"="+cl.session)
	}
	start := time.Now()
	res, err := c.http.Do(req)
	if err != nil {
		c.record(cl.op, time.Since(start), 0)
		return fmt.Errorf("%s: %w", name, err)
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer))
	c.record(cl.op, time.Since(start), res.StatusCode)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return answer(name, res, data, cl)
}

func answer(name string, res *http.Response, data []byte, cl call) error {
	if res.StatusCode >= http.StatusBadRequest {
		se := &statusError{call: name, status: res.StatusCode, body: strings.TrimSpace(string(data))}
		if res.StatusCode == http.StatusTooManyRequests {
			wait := time.Second
			if s, err := strconv.Atoi(res.Header.Get("Retry-After")); err == nil && s > 0 {
				wait = time.Duration(s) * time.Second
			}
			return &retryAfter{statusError: se, wait: wait}
		}
		return se
	}
	if cl.cookies != nil {
		*cl.cookies = res.Cookies()
	}
	if cl.out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, cl.out); err != nil {
			return fmt.Errorf("%s: answer: %w", name, err)
		}
	}
	return nil
}

func (c *client) record(op string, took time.Duration, status int) {
	if c.rec != nil && op != "" {
		c.rec.Request(op, took, status)
	}
}

// authorities are the system's authorities and the one in caFile, if named.
func authorities(caFile string) (*x509.CertPool, error) {
	pool, err := x509.SystemCertPool()
	if err != nil {
		pool = x509.NewCertPool()
	}
	if caFile == "" {
		return pool, nil
	}
	pem, err := os.ReadFile(caFile) //nolint:gosec // the operator names the file
	if err != nil {
		return nil, err
	}
	if !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("%s: no certificate", caFile)
	}
	return pool, nil
}

// apiClient multiplexes the requests over HTTP/2 as a browser does;
// sockets dials each realtime connection over a connection of its own.
func apiClient(pool *x509.CertPool) *http.Client {
	return &http.Client{Timeout: time.Minute, Transport: &http.Transport{
		TLSClientConfig:     &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12},
		ForceAttemptHTTP2:   true,
		MaxIdleConnsPerHost: 64,
	}}
}

func sockets(pool *x509.CertPool) *http.Client {
	return &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}},
		TLSNextProto:    map[string]func(string, *tls.Conn) http.RoundTripper{},
	}}
}

// Unwrap lets statusOf see the status of a 429.
func (e *retryAfter) Unwrap() error { return e.statusError }
