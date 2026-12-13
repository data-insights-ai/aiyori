// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package limits holds the bounds of a request in one place: body sizes,
// the contract's limits, rate limits, deadlines and transfer rates. A
// module asks for a limiter by name (module.Core.Limiter) instead of
// building its own, so an operator finds and tunes every bound here.
package limits

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/identity/pictures"
)

// MaxBody bounds every request body: the passkey answers are a few KiB,
// and anonymous sign-in operations must not let a caller fill the api's
// memory. A message (40000 characters, up to 4 bytes each, more when JSON
// escapes them) gets MaxMessageBody, an upload MaxUploadBody: the file
// (chat.MaxAttachmentSize) and room to spare, an avatar MaxAvatarBody
// (pictures.MaxAvatarSize and room), the workspace's logo MaxLogoBody
// (pictures.MaxLogoUpload and room);
// a module's operation or endpoint sets its own in its fragment
// (x-body-limit, contractroutes.go). deploy/web/Caddyfile holds the same limits.
const (
	MaxBody        = 64 << 10
	MaxMessageBody = 256 << 10
	MaxUploadBody  = 26 << 20
	MaxAvatarBody  = 6 << 20
	MaxLogoBody    = pictures.MaxLogoUpload + 64<<10
)

// ErrTooSlow is a request body cut off on its connection's deadline: the
// client stalled for the idle time or sent slower than the minimum rate
// (StackOptions). The client's fault, so 408 and never 500, whatever
// wraps it.
var ErrTooSlow = errors.New("the request body came too slowly")

// LimitBody bounds a request's body by BodyLimitOf, marks a read cut off
// on its deadline with ErrTooSlow, and runs a large body on one of the
// LargeBodies slots.
func LimitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = cutOffBody{http.MaxBytesReader(w, r.Body, BodyLimitOf(r))}
		boundLargeBody(next, w, r)
	})
}

// cutOffBody marks a read that failed on the connection's deadline, which
// is the client's, not a server's it calls.
type cutOffBody struct{ io.ReadCloser }

func (b cutOffBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil && errors.Is(err, os.ErrDeadlineExceeded) {
		err = fmt.Errorf("%w: %w", ErrTooSlow, err)
	}
	return n, err
}

// BodyLimitOf is MaxMessageBody for what carries a message's text (posting,
// editing), MaxUploadBody for an upload,
// an image's limit (imageLimit) and
// what a module's operation sets
// (x-body-limit).
func BodyLimitOf(r *http.Request) int64 {
	if limit, ok := imageLimit(r); ok {
		return limit
	}
	if limit, ok := BodyLimit(r); ok {
		return limit
	}
	p := r.URL.Path
	switch {
	case r.Method == http.MethodPost && strings.HasPrefix(p, "/api/v1/channels/") && strings.HasSuffix(p, "/attachments"):
		return MaxUploadBody
	case r.Method == http.MethodPost && strings.HasPrefix(p, "/api/v1/channels/") && strings.HasSuffix(p, "/messages"),
		r.Method == http.MethodPatch && strings.HasPrefix(p, "/api/v1/messages/"):
		return MaxMessageBody
	}
	return MaxBody
}

// imageLimit is MaxAvatarBody for an avatar and MaxLogoBody for the logo.
func imageLimit(r *http.Request) (int64, bool) {
	if r.Method != http.MethodPut {
		return 0, false
	}
	switch r.URL.Path {
	case "/api/v1/me/avatar":
		return MaxAvatarBody, true
	case "/api/v1/workspace/logo":
		return MaxLogoBody, true
	}
	return 0, false
}

// LargeBody reports whether r may carry a body larger than a message's
// (BodyLimitOf above MaxMessageBody): an image, a file, a module's operation
// with a larger x-body-limit. Like an upload it takes no request slot and
// is not read ahead (InFlight); its read stays under the body deadline
// (StackOptions). Read ahead, a few such bodies held open would spend the
// memory every other request's body needs.
func LargeBody(r *http.Request) bool { return BodyLimitOf(r) > MaxMessageBody }
