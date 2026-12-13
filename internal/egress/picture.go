// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package egress

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// Limits of fetching a sign-on picture. A Google profile picture of 256
// pixels has some ten KiB; maxPicture leaves it ample room.
const (
	pictureTimeout = 3 * time.Second
	maxPicture     = 1 << 20
)

// ErrNotAPicture: a picture's answer was no image, or too large.
var ErrNotAPicture = errors.New("egress: not a picture")

// Picture fetches the picture an identity provider names for a person
// (identity/pictures, the Google profile picture): one GET without
// cookies to a public https address, following no redirect, within
// pictureTimeout. The answer must be 2xx, at most maxPicture and an image
// by its bytes; its body is read already. The caller checks the host
// before; an error never carries the URL.
func (c *Client) Picture(ctx context.Context, raw string) (File, error) {
	f, err := fetch(ctx, c.pictures, raw, maxPicture)
	switch {
	case errors.Is(err, ErrBlocked):
		return File{}, err
	case err != nil:
		return File{}, fmt.Errorf("%w: %w", ErrNotAPicture, err)
	}
	defer func() { _ = f.Body.Close() }() // read to its limit; nothing to report
	if !strings.HasPrefix(f.ContentType, "image/") {
		return File{}, fmt.Errorf("%w: type %q", ErrNotAPicture, f.ContentType)
	}
	data, err := io.ReadAll(f.Body)
	switch {
	case err != nil:
		return File{}, fmt.Errorf("%w: %w", ErrNotAPicture, err)
	case len(data) > maxPicture:
		return File{}, fmt.Errorf("%w: over %d bytes", ErrNotAPicture, maxPicture)
	}
	return File{Name: "picture", ContentType: f.ContentType, Body: io.NopCloser(bytes.NewReader(data))}, nil
}
