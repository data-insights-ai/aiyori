// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi is the scim module's HTTP adapter: the SCIM endpoint
// under /api/v1/scim/v2, which the api mounts behind a key's
// authentication and rate limit (x-endpoints in api/modules/scim.yaml),
// and the contract's operations of the connections.
package httpapi

import (
	"cmp"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/scim"
	"github.com/data-insights-ai/aiyori/internal/modules/scim/internal/protocol"
)

// Prefix is the endpoint's path, under the api's.
const Prefix = "/api/v1/scim/v2"

// Endpoint answers SCIM's requests.
type Endpoint struct {
	provisioning scim.Provisioning
	groups       scim.Groups
	// base is the endpoint's address (PUBLIC_URL and Prefix), for the
	// resources' locations; docs the handbook's page.
	base, docs string
	mux        *http.ServeMux
	// logger takes what a 500 hides from the provider.
	logger *slog.Logger
}

// NewEndpoint serves the endpoint at base, the public address of Prefix.
func NewEndpoint(p scim.Provisioning, g scim.Groups, base, docs string, logger *slog.Logger) *Endpoint {
	e := &Endpoint{provisioning: p, groups: g, base: base, docs: docs, mux: http.NewServeMux(), logger: cmp.Or(logger, slog.Default())}
	routes := map[string]func(*http.Request) (int, any, error){
		"GET /Users": e.listUsers, "POST /Users": e.createUser,
		"GET /Users/{id}": e.getUser, "PUT /Users/{id}": e.replaceUser, "PATCH /Users/{id}": e.patchUser, "DELETE /Users/{id}": e.deleteUser,
		"GET /Groups": e.listGroups, "POST /Groups": e.createGroup,
		"GET /Groups/{id}": e.getGroup, "PUT /Groups/{id}": e.replaceGroup, "PATCH /Groups/{id}": e.patchGroup, "DELETE /Groups/{id}": e.deleteGroup,
		"GET /ServiceProviderConfig": e.discovery(e.config), "GET /ResourceTypes": e.discovery(e.resourceTypes),
		"GET /Schemas": e.discovery(e.schemas),
	}
	for pattern, h := range routes {
		method, path, _ := strings.Cut(pattern, " ")
		e.mux.Handle(method+" "+Prefix+path, e.answer(h))
	}
	return e
}

// ServeHTTP implements http.Handler.
func (e *Endpoint) ServeHTTP(w http.ResponseWriter, r *http.Request) { e.mux.ServeHTTP(w, r) }

// answer writes what h answers as SCIM's JSON, an error as SCIM's error
// message, and notes the outcome as the connection's state.
func (e *Endpoint) answer(h func(*http.Request) (int, any, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status, body, err := h(r)
		failure := ""
		if err != nil {
			var kind, detail string
			status, kind, detail = statusOf(err)
			body = protocol.Problem(status, kind, detail)
			if status == http.StatusInternalServerError {
				e.logger.ErrorContext(r.Context(), "scim request failed", slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err))
			}
			failure = strconv.Itoa(status) + " " + detail
		}
		// The state is a convenience: a failure to note it fails nothing.
		_ = e.provisioning.Synced(r.Context(), failure)
		w.Header().Set("Content-Type", protocol.ContentType)
		w.WriteHeader(status)
		if body != nil {
			_ = json.MarshalWrite(w, body)
		}
	})
}

// statusOf is an error's status, scimType and detail; the detail of
// identity's and the groups module's errors names fields, never values.
func statusOf(err error) (int, string, string) {
	if p, ok := protocol.AsError(err); ok {
		return http.StatusBadRequest, p.Type, p.Detail
	}
	detail := strings.TrimPrefix(strings.TrimPrefix(err.Error(), identity.ErrConflict.Error()+": "), identity.ErrInvalidInput.Error()+": ")
	switch {
	case errors.Is(err, identity.ErrUnauthenticated):
		return http.StatusUnauthorized, "", "the request needs the connection's token"
	case errors.Is(err, identity.ErrForbidden):
		return http.StatusForbidden, "", "only the connection's token provisions"
	case errors.Is(err, identity.ErrNotFound):
		return http.StatusNotFound, "", "no such resource"
	case errors.Is(err, identity.ErrConflict):
		return http.StatusConflict, protocol.Uniqueness, detail
	case errors.Is(err, identity.ErrInvalidInput):
		return http.StatusBadRequest, protocol.InvalidValue, detail
	case errors.Is(err, identity.ErrRateLimited):
		return http.StatusTooManyRequests, "", "too many requests"
	}
	return http.StatusInternalServerError, "", "the request failed"
}

// body reads a request's JSON object within protocol.MaxBody.
func body(r *http.Request) ([]byte, error) {
	raw, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, protocol.MaxBody))
	if err != nil {
		return nil, &protocol.Error{Type: protocol.InvalidSyntax, Detail: "the body could not be read"}
	}
	return raw, nil
}

func pathID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return uuid.UUID{}, identity.ErrNotFound
	}
	return id, nil
}

// page reads startIndex (from 1) and count (at most protocol.MaxPage, 0
// for the total only).
func page(r *http.Request) (start, count int, err error) {
	start, count = 1, protocol.MaxPage
	q := r.URL.Query()
	if v := q.Get("startIndex"); v != "" {
		if start, err = strconv.Atoi(v); err != nil {
			return 0, 0, &protocol.Error{Type: protocol.InvalidValue, Detail: "startIndex: a number"}
		}
		start = max(start, 1)
	}
	if v := q.Get("count"); v != "" {
		if count, err = strconv.Atoi(v); err != nil {
			return 0, 0, &protocol.Error{Type: protocol.InvalidValue, Detail: "count: a number"}
		}
		count = min(max(count, 0), protocol.MaxPage)
	}
	return start, count, nil
}

// filter reads the list's filter: attr eq "value" of one of attrs.
func filter(r *http.Request, attrs ...string) (protocol.Filter, error) {
	raw := r.URL.Query().Get("filter")
	if raw == "" {
		return protocol.Filter{}, nil
	}
	f, err := protocol.ParseFilter(raw)
	if err != nil {
		return protocol.Filter{}, err
	}
	for _, a := range attrs {
		if strings.EqualFold(f.Attr, a) {
			f.Attr = a
			return f, nil
		}
	}
	return protocol.Filter{}, &protocol.Error{Type: protocol.InvalidFilter, Detail: fmt.Sprintf("filter: on %s only", strings.Join(attrs, " or "))}
}

// discovery answers what body returns, which is static, to the connection's
// key only, as every other route does (docs/explanation/provisioning.md).
func (e *Endpoint) discovery(body func() any) func(*http.Request) (int, any, error) {
	return func(r *http.Request) (int, any, error) {
		if _, err := e.provisioning.Caller(r.Context(), false); err != nil {
			return 0, nil, err
		}
		return http.StatusOK, body(), nil
	}
}

func (e *Endpoint) config() any { return protocol.ServiceProviderConfig(e.base, e.docs) }

func (e *Endpoint) resourceTypes() any {
	types := protocol.ResourceTypes(e.base)
	return protocol.List(len(types), 1, types)
}

func (e *Endpoint) schemas() any {
	all := protocol.Schemas(e.base)
	return protocol.List(len(all), 1, all)
}
