// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package egress

import (
	"errors"
	"io"
	"time"
)

// ErrBlocked: the egress guard refused the address of a URL
// (docs/adr/0013-egress.md); every client's error wraps it then.
var ErrBlocked = errors.New("egress: address refused")

// Request is one signed POST to an outside URL.
type Request struct {
	URL     string
	Body    []byte
	Headers map[string]string
	// Internal lets the request reach a listed internal host: only for an
	// integration an admin created.
	Internal bool
	// Receiver names whose receiver this is (a webhook's or command's
	// integration, a share): with the URL it keys the breaker that stops
	// calls to a receiver that is down, so one owner's failing endpoint
	// never pauses another's on the same host. Empty: no breaker (a call
	// a person waits for once, such as a share's connect).
	Receiver string
}

// Response is an outside service's answer, its body cut at MaxAnswer.
type Response struct {
	Status int
	Body   []byte
	// RetryAfter is the wait the answer's Retry-After asks for; 0 without one.
	RetryAfter time.Duration
}

// File is a file fetched from a URL, its type detected from its bytes.
type File struct {
	Name        string
	ContentType string
	Body        io.ReadCloser
}
