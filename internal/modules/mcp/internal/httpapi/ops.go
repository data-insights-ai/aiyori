// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/bds421/rho-kit/core/v2/safecast"
	kitmcp "github.com/bds421/rho-kit/httpx/v2/mcp"
)

// Ops is the API inside the api: every call, of a task tool or of
// call_api, is the operation's own HTTP request with the caller's
// context, so the scopes middleware, a key's channel limit, the body
// limits and the services decide as for a call over HTTP.
type Ops struct {
	tools     []Tool
	byName    map[string]Tool
	api       http.Handler
	maxAnswer int64
	MaxFile   int64
	// maxCalls is how many operations one tool call may make.
	maxCalls int
	// transfers holds a slot per tool call that carries a file.
	transfers chan struct{}
	opTimeout time.Duration
	// allows reports whether the caller's key may call an operation;
	// open, whether its module is switched on (Settings.Open).
	allows func(context.Context, Tool) bool
	open   func(string) bool
	// needs are the operations each task tool calls (Offer.Needs).
	needs map[string][]string
	// challenge is the step-up's WWW-Authenticate (Settings.InsufficientScope).
	challenge func(scopes []string) string
}

// callable says whether the caller may call t now: its key may, and its
// module is on.
func (o *Ops) callable(ctx context.Context, t Tool) bool {
	return o.allows(ctx, t) && (o.open == nil || o.open(t.Name))
}

func newOps(tools []Tool, api http.Handler, s Settings) *Ops {
	o := &Ops{tools: tools, byName: make(map[string]Tool, len(tools)), api: api, maxAnswer: s.MaxAnswer, MaxFile: s.MaxFile,
		maxCalls: s.MaxCalls, transfers: make(chan struct{}, max(1, s.MaxTransfers)), opTimeout: s.OperationTimeout, allows: s.Allows, open: s.Open,
		needs: map[string][]string{}, challenge: s.InsufficientScope}
	for _, t := range tools {
		o.byName[t.Name] = t
	}
	return o
}

func (o *Ops) has(name string) bool {
	_, ok := o.byName[name]
	return ok
}

// Do runs the operation and keeps its answer.
func (o *Ops) Do(ctx context.Context, name string, args map[string]any) (*recorder, error) {
	t, ok := o.byName[name]
	if !ok {
		return nil, Problem(fmt.Sprintf("there is no operation %s; describe_api lists them", name))
	}
	if tool, ok := ctx.Value(toolKey{}).(string); ok && !o.declares(tool, name) {
		return nil, fmt.Errorf("mcp: the tool %s calls %s, which its Offer does not declare", tool, name)
	}
	if err := spend(ctx); err != nil {
		return nil, err
	}
	if err := kitmcp.Charge(ctx); err != nil {
		if limited, ok := errors.AsType[*kitmcp.CallLimitedError](err); ok {
			return nil, Problem(fmt.Sprintf("the API key is over its rate limit; try again in %s", limited.RetryAfter.Round(time.Second)))
		}
		return nil, err
	}
	if o.opTimeout > 0 && !t.transfer {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, o.opTimeout)
		defer cancel()
	}
	if lacksScope(ctx, t.Scopes...) {
		return nil, Problem(fmt.Sprintf("%s needs the scope %s, which this connection lacks", name, t.Scope))
	}
	req, err := request(ctx, t, args)
	if err != nil {
		return nil, Problem(fmt.Sprintf("%s: %v", name, err))
	}
	rec := &recorder{header: http.Header{}, limit: o.maxAnswer}
	o.api.ServeHTTP(rec, req)
	if rec.over {
		return nil, Problem(fmt.Sprintf("the answer of %s is larger than a tool result may be (%d bytes); call %s %s%s over HTTP",
			name, o.maxAnswer, t.Method, BasePath, t.Path))
	}
	return rec, nil
}

// declares reports whether the task tool may call op: one of its Needs or
// May, or any for a tool that declares none (call_api).
func (o *Ops) declares(tool, op string) bool {
	declared, ok := o.needs[tool]
	return !ok || slices.Contains(declared, op)
}

// Fetch runs the operation and decodes its JSON answer into T; any
// answer but a success is a refusal.
func Fetch[T any](ctx context.Context, o *Ops, name string, args map[string]any) (T, error) {
	var out T
	rec, err := o.Do(ctx, name, args)
	if err != nil {
		return out, err
	}
	if rec.Code() >= http.StatusMultipleChoices {
		return out, RefusalOf(name, rec)
	}
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			return out, fmt.Errorf("decode the answer of %s: %w", name, err)
		}
	}
	return out, nil
}

// Problem is a failure the agent can act on; its text reaches it.
type Problem string

func (p Problem) Error() string { return string(p) }

// refusal is an operation's answer that is not a success, with the
// detail the API gave (the missing scope, the field).
type refusal struct {
	op     string
	status int
	detail string
}

// RefusalOf is the error of operation op whose recorded answer was no
// success, with the problem's detail, so the agent learns what to change.
func RefusalOf(op string, rec *recorder) refusal {
	var p struct {
		Detail string `json:"detail"`
		Title  string `json:"title"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &p) // a problem without details still has its status
	return refusal{op: op, status: rec.Code(), detail: cmp.Or(p.Detail, p.Title)}
}

func (r refusal) Error() string {
	switch r.status {
	case http.StatusUnauthorized:
		return "the API key is unknown, expired or revoked"
	case http.StatusForbidden:
		return fmt.Sprintf("%s was refused: %s", r.op, cmp.Or(r.detail, "the key or its account may not do this"))
	case http.StatusNotFound:
		return fmt.Sprintf("%s: not found, or out of this key's reach (a key limited to channels reaches only those)", r.op)
	}
	return fmt.Sprintf("%s answered %d: %s", r.op, r.status, cmp.Or(r.detail, http.StatusText(r.status)))
}

// IsStatus tells whether err is an operation's refusal with status, so a
// tool can treat an expected answer (a 404) as a result, not a failure.
func IsStatus(err error, status int) bool {
	r, ok := errors.AsType[refusal](err)
	return ok && r.status == status
}

// request is the HTTP request of a call; the input schema has already
// checked the arguments' shape for call_api, the task tools build them.
func request(ctx context.Context, t Tool, in map[string]any) (*http.Request, error) {
	path := t.Path
	query := url.Values{}
	for _, p := range t.params {
		v, ok := in[p.name]
		if !ok || v == nil || v == "" {
			continue
		}
		values, err := texts(v, p.array)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p.name, err)
		}
		if p.in == "path" {
			path = strings.ReplaceAll(path, "{"+p.name+"}", url.PathEscape(values[0]))
			continue
		}
		query[p.name] = values
	}
	if strings.Contains(path, "{") {
		return nil, errors.New("a path parameter is missing")
	}
	body, contentType, err := requestBody(t, in)
	if err != nil {
		return nil, err
	}
	target := BasePath + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, t.Method, target, body)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if t.keyed {
		if key := idempotencyKey(ctx, t.Name); key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
	}
	return req, nil
}

func requestBody(t Tool, in map[string]any) (io.Reader, string, error) {
	switch {
	case t.body && in["body"] != nil:
		// The same input is the same body, or an Idempotency-Key sent again
		// is refused as another request's.
		raw, err := json.Marshal(in["body"], json.Deterministic(true))
		if err != nil {
			return nil, "", fmt.Errorf("body: %w", err)
		}
		return bytes.NewReader(raw), "application/json", nil
	case t.binary:
		content, _ := in["content"].(string)
		raw, err := base64.StdEncoding.DecodeString(content)
		if err != nil {
			return nil, "", errors.New("content: not base64")
		}
		return bytes.NewReader(raw), "application/octet-stream", nil
	}
	return http.NoBody, "", nil
}

// texts is a parameter's value as it goes into a path or query.
func texts(v any, array bool) ([]string, error) {
	if !array {
		s, err := text(v)
		return []string{s}, err
	}
	items, ok := v.([]any)
	if !ok {
		return nil, errors.New("not a list")
	}
	out := make([]string, len(items))
	for i, item := range items {
		s, err := text(item)
		if err != nil {
			return nil, err
		}
		out[i] = s
	}
	return out, nil
}

func text(v any) (string, error) {
	switch v := v.(type) {
	case string:
		return v, nil
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64), nil
	case int:
		return strconv.Itoa(v), nil
	case bool:
		return strconv.FormatBool(v), nil
	}
	return "", errors.New("not a string, number or boolean")
}

// budgetKey carries the operations a tool call may still make.
type budgetKey struct{}

// withBudget gives one tool call its budget of operations, beside the rate
// limits each operation counts against (Settings.Limits).
func withBudget(ctx context.Context, calls int) context.Context {
	left := new(atomic.Int32)
	left.Store(safecast.IntToInt32(calls))
	return context.WithValue(ctx, budgetKey{}, left)
}

// spend takes one operation from the call's budget; safe for concurrent
// use, should a tool call its operations in parallel.
func spend(ctx context.Context) error {
	left, ok := ctx.Value(budgetKey{}).(*atomic.Int32)
	if !ok {
		return nil // a call outside the endpoint (llms.txt) makes none
	}
	if left.Add(-1) < 0 {
		return Problem("this call needs more API calls than one tool call may make; narrow it (a channel id, fewer messages) or use call_api")
	}
	return nil
}
