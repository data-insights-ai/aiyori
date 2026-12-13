// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package google

import "context"

// API sends a request to Google's REST APIs with a person's token, through
// the egress client of Google. Its errors are the module's: 401 is
// ErrGrantRefused; 403 ErrUnavailable and ErrPolicy, with Google's reason;
// 404 ErrNotFound and ErrGone; 409 ErrConflict and ErrExists; any other
// failure ErrUnavailable, a refused address egress.ErrBlocked. The wire's
// Google client satisfies it.
type API interface {
	// Send sends body as JSON (none when nil) to target and reads a 2xx
	// answer as JSON into out (nil: ignored).
	Send(ctx context.Context, access, method, target string, body []byte, out any) error
}

// Send is a request of another module to Google with a person's token,
// such as the meetings module's to Meet, under this module's client and
// bounds (API).
func (s *Service) Send(ctx context.Context, access, method, target string, body []byte, out any) error {
	if s.API == nil {
		return ErrUnavailable
	}
	return s.API.Send(ctx, access, method, target, body, out)
}
