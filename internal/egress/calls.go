// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package egress

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"time"

	"github.com/bds421/rho-kit/httpx/v2"
	"github.com/bds421/rho-kit/security/v2/netutil"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Send implements the integrations' Sender: one POST, its answer read up to
// MaxAnswer, with the wait a Retry-After asks for. A non-2xx status is an
// answer, not an error. Only a request marked Internal may reach a listed
// host. A receiver (Request.Receiver) that failed its last calls, or
// whose address the guard refused that often, is not called
// (ErrReceiverDown).
func (c *Client) Send(ctx context.Context, r Request) (Response, error) {
	req, err := request(withReceiver(ctx, r.Receiver), http.MethodPost, r.URL, bytes.NewReader(r.Body))
	if err != nil {
		return Response{}, err
	}
	for name, value := range r.Headers {
		req.Header.Set(name, value)
	}
	var resp *http.Response
	err = c.refused(ctx, r.Receiver, r.URL, func() error {
		resp, err = c.client(r.Internal).Do(req) //nolint:bodyclose // closed below
		return err
	})
	if errors.Is(err, netutil.ErrEgressHostDown) {
		return Response{}, ErrReceiverDown
	}
	if err != nil {
		return Response{}, Blocked(err)
	}
	defer func() { _ = resp.Body.Close() }() // read to its limit; nothing to report
	wait, _ := httpx.ParseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxAnswer))
	if err != nil {
		return Response{Status: resp.StatusCode, RetryAfter: wait}, fmt.Errorf("read the answer: %w", err)
	}
	return Response{Status: resp.StatusCode, Body: body, RetryAfter: wait}, nil
}

// sniffLen is what HTTP's content sniffing reads, as for uploads.
const sniffLen = 512

// Fetch implements the integrations' Fetcher: a GET whose file is at most
// chat.MaxAttachmentSize (chat cuts it off too), typed from its first
// bytes as uploads are, never from the server's Content-Type. The
// caller closes the body; ctx bounds the whole download. A file comes
// from public https addresses only: whoever holds an incoming webhook's
// token names it, and the allowlist is not theirs.
func (c *Client) Fetch(ctx context.Context, raw string) (File, error) {
	f, err := fetch(ctx, c.fetch, raw, chat.MaxAttachmentSize)
	if err != nil {
		return File{}, err
	}
	f.Name = fileName(raw)
	return f, nil
}

// fetch GETs a file of at most limit bytes through client: a 2xx answer
// whose body is cut after limit+1 bytes, so the caller sees one too many,
// typed from its first bytes. The caller closes the body. An error never
// carries the URL.
func fetch(ctx context.Context, client *http.Client, raw string, limit int64) (File, error) {
	req, err := request(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return File{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return File{}, Blocked(withoutURL(err))
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 || resp.ContentLength > limit {
		_ = resp.Body.Close() // refused unread
		return File{}, fmt.Errorf("fetch: status %d, length %d", resp.StatusCode, resp.ContentLength)
	}
	body := bufio.NewReaderSize(resp.Body, sniffLen)
	head, _ := body.Peek(sniffLen) // a shorter file is all head; a read error surfaces in the reader's
	return File{
		ContentType: http.DetectContentType(head),
		Body:        readCloser{Reader: io.LimitReader(body, limit+1), Closer: resp.Body},
	}, nil
}

// withoutURL drops the URL net/http names in an error, which a log must
// not get whole: it may carry a token.
func withoutURL(err error) error {
	if u, ok := errors.AsType[*url.Error](err); ok {
		return fmt.Errorf("%s: %w", u.Op, u.Err)
	}
	return err
}

// request builds a call; the client checks its URL as it sends it.
func request(ctx context.Context, method, raw string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, raw, body)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBlocked, err)
	}
	return req, nil
}

type readCloser struct {
	io.Reader
	io.Closer
}

// fileName is the URL's last path element, or "file".
func fileName(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "file"
	}
	if name := path.Base(u.Path); name != "." && name != "/" && name != "" {
		return name
	}
	return "file"
}
