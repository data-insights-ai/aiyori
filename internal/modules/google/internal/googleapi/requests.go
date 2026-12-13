// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package googleapi

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/bds421/rho-kit/security/v2/netutil"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// The bounds of one request to Google, which the egress client of Google
// is built with (egress.Client.Google). MaxAnswer is the largest answer
// read, a JSON answer: a mail thread in full, whose mails carry their
// text and small files inline, and a mail's attachment of up to
// mymail.MaxAttachment in base64; a Drive file of MaxFileBytes is below
// it. Timeout lets such a download finish on a slow line.
const (
	MaxAnswer = 64 << 20
	Timeout   = 2 * time.Minute
)

// do sends req and reads a 2xx answer as JSON into out (nil: ignored), at
// most MaxAnswer bytes of it.
// 401 refuses the grant (revoked or expired). 403 is Google's policy, such
// as Meet off for the account or the API not enabled in the app's
// project: the grant still holds, so it is no refusal of it, and its
// reason goes to the person. 404 is ErrGone, 409 a resource that exists
// already; 429 and 5xx are worth trying again later.
func (c *Client) do(req *http.Request, out any) error {
	resp, err := c.answered(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if out == nil {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxAnswer+1))
	if err != nil {
		return fmt.Errorf("%w: %w", google.ErrUnavailable, err)
	}
	if len(body) > MaxAnswer {
		return fmt.Errorf("%w: the answer is larger than %d bytes", google.ErrUnavailable, MaxAnswer)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("%w: the answer is no JSON Google sends", google.ErrUnavailable)
	}
	return nil
}

// answered sends req and answers a successful response, whose body the
// caller closes, or the error its status means (do).
func (c *Client) answered(req *http.Request) (*http.Response, error) {
	// #nosec G704 -- the egress client checks every address at connect time (ADR 0013); the callers' targets are Google's hosts
	resp, err := c.http.Do(req)
	if err != nil {
		if errors.Is(err, netutil.ErrEgressRefused) {
			return nil, fmt.Errorf("%w: %w", egress.ErrBlocked, err)
		}
		return nil, fmt.Errorf("%w: %w", google.ErrUnavailable, err)
	}
	var refused error
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		refused = google.ErrGrantRefused
	case resp.StatusCode == http.StatusForbidden:
		refused = fmt.Errorf("%w: %w", google.ErrUnavailable, policyRefusal(resp.Body))
	case resp.StatusCode == http.StatusNotFound:
		refused = fmt.Errorf("%w: %w", google.ErrNotFound, google.ErrGone)
	case resp.StatusCode == http.StatusConflict:
		refused = fmt.Errorf("%w: %w", google.ErrConflict, google.ErrExists)
	case resp.StatusCode == http.StatusBadRequest:
		refused = &rejected{reason: googleReason(resp.Body)}
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		refused = fmt.Errorf("%w: status %d", google.ErrUnavailable, resp.StatusCode)
	}
	if refused != nil {
		_ = resp.Body.Close()
		return nil, refused
	}
	return resp, nil
}

// Send implements google.API: a JSON request with the person's token and
// body (none when nil), its answer read into out.
func (c *Client) Send(ctx context.Context, access, method, target string, body []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+access)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.do(req, out)
}

// change sends a change (POST, PATCH, DELETE) with the person's token
// and body as JSON (none when nil), and reads the answer into out (nil:
// ignored). Google refusing it as malformed is google.ErrInvalidInput with
// its reason, which the person or the model fixes.
func (c *Client) change(ctx context.Context, method, access, target string, body []byte, out any) error {
	return asInput(c.Send(ctx, access, method, target, body, out))
}

// rejected is Google refusing a request as malformed (400): unavailable
// to a reader, which sent what Google took before; a change the person
// asked for reads it as their input to fix (asInput).
type rejected struct{ reason string }

func (e *rejected) Error() string {
	return fmt.Sprintf("%v: Google refused the request: %s", google.ErrUnavailable, e.reason)
}

func (e *rejected) Unwrap() error { return google.ErrUnavailable }

// asInput is a rejected request as google.ErrInvalidInput, the caller's
// error of input to fix.
func asInput(err error) error {
	if r, ok := errors.AsType[*rejected](err); ok {
		return fmt.Errorf("%w: Google refused it: %s", google.ErrInvalidInput, r.reason)
	}
	return err
}

// googleReason is the code and the start of the message of Google's error
// answer, which name no person or token; empty when it has none.
func googleReason(body io.Reader) string {
	var answer struct {
		Error struct {
			Message string `json:"message"`
			Status  string `json:"status"`
			Errors  []struct {
				Reason string `json:"reason"`
			} `json:"errors"`
		} `json:"error"`
	}
	if json.UnmarshalRead(io.LimitReader(body, 4<<10), &answer) != nil {
		return ""
	}
	reason := answer.Error.Status
	if len(answer.Error.Errors) > 0 && answer.Error.Errors[0].Reason != "" {
		reason = answer.Error.Errors[0].Reason
	}
	message := answer.Error.Message
	if r := []rune(message); len(r) > 200 {
		message = string(r[:200])
	}
	if reason == "" && message == "" {
		return ""
	}
	return reason + ": " + message
}

// policyRefusal is google.ErrPolicy with Google's reason from body, so an
// operator reads which one it is (accessNotConfigured: the API is off
// for the app's project; insufficientPermissions; a Workspace policy).
func policyRefusal(body io.Reader) error {
	if reason := googleReason(body); reason != "" {
		return fmt.Errorf("%w (Google: %s)", google.ErrPolicy, reason)
	}
	return google.ErrPolicy
}
