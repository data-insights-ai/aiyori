// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package idempotency

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"net/http"
	"strings"
	"uuid"

	kitidem "github.com/bds421/rho-kit/data/v2/idempotency"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// readPrefix marks a route's About as the read of what it creates ("get
// ", the read's operationId and its path pattern; x-idempotent: get
// <operationId>): its key keeps only the created id, never the answer,
// and a replay reads it again as the caller. What was deleted, erased or
// removed by retention since, or what the caller may no longer reach, is
// gone; no kept copy outlives it.
const readPrefix = "get "

// read is the GET that reads what a route kept by its id created.
type read struct{ operation, path string }

// readIn is the read of the route of ctx, if it is kept by its id.
func readIn(ctx context.Context) (read, bool) {
	about, _ := ctx.Value(aboutKey{}).(string)
	rest, ok := strings.CutPrefix(about, readPrefix)
	if !ok {
		return read{}, false
	}
	operation, path, ok := strings.Cut(rest, " ")
	return read{operation, path}, ok && strings.Contains(path, "{")
}

// Permits reports whether the caller of ctx may call an operation by its
// rights alone (a key's scopes, a guest's limits), before it asks for
// any one thing.
type Permits func(ctx context.Context, operationID string) bool

// Reads has replays of the routes kept by their id read through
// operations, the contract's handler behind authentication, by a caller
// permits lets call the read; without it such a replay is gone.
func (k *Kept) Reads(operations http.Handler, permits Permits) {
	k.read, k.permits = operations, permits
}

// createdID is the body a key keeps of a create's success: the id alone.
type createdID struct {
	ID uuid.UUID `json:"id"`
}

// idOnly is resp with nothing kept but the created id: no content of
// what was created stays in the store.
func idOnly(resp kitidem.CachedResponse) kitidem.CachedResponse {
	id, _ := idOf(resp.Body, "id")
	body, err := json.Marshal(createdID{ID: id})
	if err != nil {
		panic(err)
	}
	return kitidem.CachedResponse{StatusCode: resp.StatusCode, Headers: map[string][]string{"Content-Type": {"application/json"}}, Body: body}
}

// reread answers a replay of a create kept by its id: the created thing
// as the read answers it now for the caller, with the first answer's
// status, or 410 created-gone when the read refuses it (deleted, or out
// of the caller's reach). A read that cannot answer now (5xx, 429: its
// module switched off, the database away) is passed on as it is, so the
// client retries instead of taking what it created for gone. A caller
// whose rights do not take in the read (a key that may create but not
// read) gets 403 created-unreadable with the id the first answer gave,
// which reveals nothing more; the create's success schema has no place
// for an answer of the id alone.
func (k *Kept) reread(ctx context.Context, r read, kept *kitidem.CachedResponse) *kitidem.CachedResponse {
	var c createdID
	if k.read == nil || k.permits == nil || json.Unmarshal(kept.Body, &c) != nil || c.ID == (uuid.UUID{}) {
		return created(api.ProblemCreatedGone, c.ID)
	}
	if !k.permits(ctx, r.operation) {
		return created(api.ProblemCreatedUnreadable, c.ID)
	}
	target := r.path[:strings.Index(r.path, "{")] + c.ID.String() + r.path[strings.Index(r.path, "}")+1:]
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return created(api.ProblemCreatedGone, c.ID)
	}
	rec := &readAnswer{header: http.Header{}, status: http.StatusOK}
	k.read.ServeHTTP(rec, req)
	if retryable(rec.status) {
		return &kitidem.CachedResponse{StatusCode: rec.status, Headers: rec.header, Body: rec.body.Bytes()}
	}
	if rec.status != http.StatusOK {
		return created(api.ProblemCreatedGone, c.ID)
	}
	return &kitidem.CachedResponse{StatusCode: kept.StatusCode, Headers: map[string][]string{"Content-Type": rec.header.Values("Content-Type")},
		Body: rec.body.Bytes(),
	}
}

// retryable is a status that says nothing about what was created, only
// that the read cannot answer now.
func retryable(status int) bool {
	return status >= http.StatusInternalServerError || status == http.StatusTooManyRequests
}

// createdProblem is the problem a replay of a create answers instead of
// what it created: its id, none of its content.
type createdProblem struct {
	api.Problem
	ID uuid.UUID `json:"id"`
}

var createdDetail = map[api.ProblemType]string{
	api.ProblemCreatedGone:       "what this key created was deleted since, or you may no longer reach it",
	api.ProblemCreatedUnreadable: "this key created it; reading it needs a scope the key does not have",
}

func created(t api.ProblemType, id uuid.UUID) *kitidem.CachedResponse {
	body, err := json.Marshal(createdProblem{Problem: t.Problem(context.Background(), createdDetail[t]), ID: id})
	if err != nil {
		panic(err)
	}
	return &kitidem.CachedResponse{StatusCode: t.Status, Headers: map[string][]string{"Content-Type": {"application/problem+json"}},
		Body: body,
	}
}

// readAnswer records the read's answer.
type readAnswer struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (a *readAnswer) Header() http.Header         { return a.header }
func (a *readAnswer) WriteHeader(status int)      { a.status = status }
func (a *readAnswer) Write(b []byte) (int, error) { return a.body.Write(b) }
