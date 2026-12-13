// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"io"
	"net/http"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/google/push"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/transcripts"
)

// Receiver is how one meeting tool's events come in: Verify checks the
// request as it came with the tool's own credential before anything reads
// it (an error is 401), Serve answers a verified one.
type Receiver struct {
	Verify func(r *http.Request) error
	Serve  func(c module.Calls, w http.ResponseWriter, r *http.Request)
}

// Receivers are the receivers of the tools whose events come in, by tool.
type Receivers map[meetings.Tool]Receiver

// toolOf is the tool a request's route names.
func toolOf(r *http.Request) meetings.Tool {
	return meetings.Tool(r.PathValue("tool"))
}

// Endpoint answers the module's signed routes (x-endpoints), which carry
// no session or key: receiveMeetingEvent hands a request to the receiver
// of the tool its path names, which verifies and answers it; a tool
// without one is refused as not set up (ErrBadToken).
func Endpoint(receivers Receivers) *module.Endpoint {
	return &module.Endpoint{
		Name: "a meeting tool's event",
		Verify: func(r *http.Request) error {
			rc, ok := receivers[toolOf(r)]
			if !ok {
				return meetings.ErrBadToken
			}
			return rc.Verify(r)
		},
		Serve: func(c module.Calls) (http.Handler, error) {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				// Verify found its receiver before.
				receivers[toolOf(r)].Serve(c, w, r)
			}), nil
		},
	}
}

// AppEvents receives the events of a tool's app (Zoom): the tool's Client
// verifies the request's headers and body with the app's webhook secret
// (meetings.Client.Verify) and reads the event; the answer is what the
// tool waits for (a URL validation) or {}.
func AppEvents(s *transcripts.Service, tool meetings.Tool) Receiver {
	return Receiver{
		Verify: func(r *http.Request) error {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				return err
			}
			return s.VerifyEvent(r.Context(), tool, meetings.SignedEvent{Header: r.Header, Body: body})
		},
		Serve: func(c module.Calls, w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			var answer []byte
			if err == nil {
				answer, err = s.ReceiveEvent(r.Context(), tool, body)
			}
			if err != nil {
				c.Problem(w, r, err)
				return
			}
			if len(answer) == 0 {
				answer = []byte("{}")
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(answer) // the status is sent; a broken connection has no one to tell
		},
	}
}

// Pushes receives a call provider's Pub/Sub pushes (Google Meet): the
// OIDC token Google issued to the push subscription's service account is
// the credential (push.Verifier), checked before the account is read, so
// a stranger's request costs no database read; the message goes to its
// route and 204 acknowledges it.
func Pushes(s *transcripts.Service, tool meetings.Tool, v push.Verifier, router push.Router) Receiver {
	return Receiver{
		Verify: func(r *http.Request) error {
			email, err := v.Verify(r.Context(), r.Header.Get("Authorization"), s.Now())
			if err != nil {
				return err
			}
			account, err := s.PushAccount(r.Context(), tool)
			if err != nil {
				return err
			}
			return push.SentBy(email, account)
		},
		Serve: func(c module.Calls, w http.ResponseWriter, r *http.Request) { servePush(c, router, w, r) },
	}
}

// servePush routes a verified push's message. A route's failure is a
// problem, and Pub/Sub delivers the message again later; a body that is
// no push is acknowledged and dropped, as Pub/Sub would only send it
// again.
func servePush(c module.Calls, router push.Router, w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		c.Problem(w, r, err)
		return
	}
	if m, err := push.Decode(body); err == nil {
		if err := router.Handle(r.Context(), m); err != nil {
			c.Problem(w, r, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
