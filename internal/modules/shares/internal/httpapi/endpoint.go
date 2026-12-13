// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"strings"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/shares"
)

// Endpoint answers the module's signed routes (x-endpoints), which the
// other workspace's server calls without a session or key:
// connectChannelShare, whose code is the credential, and
// receiveChannelShareEvent, whose signature over the event with the
// share's secret is. Verify checks the credential before the handler
// acts on the request.
func Endpoint(s *shares.Service) *module.Endpoint {
	return &module.Endpoint{
		Name: "a shared channel's other side",
		Verify: func(r *http.Request) error {
			if isEvents(r) {
				var e api.ChannelShareEvent
				if err := decode(r.Body, &e); err != nil {
					return err
				}
				return s.VerifyShareEvent(r.Context(), uuid.UUID(e.ShareId), e.Event, r.Header.Get(egress.HeaderTimestamp), r.Header.Get(egress.HeaderSignature))
			}
			var c api.ChannelShareConnect
			if err := decode(r.Body, &c); err != nil {
				return err
			}
			return s.VerifyCode(r.Context(), c.Code)
		},
		Serve: func(c module.Calls) (http.Handler, error) {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if isEvents(r) {
					if err := receive(s, r); err != nil {
						c.Problem(w, r, err)
						return
					}
					w.Header().Set("Content-Type", "application/json")
					_ = json.MarshalWrite(w, api.ChannelShareEventReceived{ProtocolVersion: shares.ProtocolVersion}) // as below
					return
				}
				out, err := connect(s, r)
				if err != nil {
					c.Problem(w, r, err)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.MarshalWrite(w, out) // the status is sent; a broken connection has no one to tell
			}), nil
		},
	}
}

func isEvents(r *http.Request) bool { return strings.HasSuffix(r.URL.Path, "/channel-shares/events") }

// decode reads a request of the other side, ignoring members it does not
// know: a newer workspace adds them (ChannelShareProtocolVersion).
func decode(body io.Reader, v any) error {
	if err := json.UnmarshalRead(body, v); err != nil {
		return fmt.Errorf("%w: body: %w", shares.ErrInvalidInput, err)
	}
	return nil
}

// receive applies a verified event.
func receive(s *shares.Service, r *http.Request) error {
	var e api.ChannelShareEvent
	if err := decode(r.Body, &e); err != nil {
		return err
	}
	return s.ReceiveShareEvent(r.Context(), uuid.UUID(e.ShareId), e.Event)
}

// connect connects with a verified code.
func connect(s *shares.Service, r *http.Request) (api.ChannelShareConnected, error) {
	var in api.ChannelShareConnect
	if err := decode(r.Body, &in); err != nil {
		return api.ChannelShareConnected{}, err
	}
	c, err := s.ConnectShare(r.Context(), shares.ShareConnect{
		Code: in.Code, URL: in.Url, ShareID: uuid.UUID(in.ShareId), Name: in.Name, ProtocolVersion: maybe.Value(in.ProtocolVersion),
	})
	if err != nil {
		return api.ChannelShareConnected{}, err
	}
	return api.ChannelShareConnected{
		ShareId: types.UUID(c.ShareID), Name: c.Name, ChannelName: c.ChannelName, Secret: c.Secret, ProtocolVersion: &c.ProtocolVersion,
	}, nil
}
