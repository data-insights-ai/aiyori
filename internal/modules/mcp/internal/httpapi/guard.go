// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"slices"
)

// maxPeek bounds what the endpoint reads of a request itself: a listing
// or an ordinary call is a few KiB; only a call with a file is larger.
const maxPeek = 64 << 10

// rpcCall is what the endpoint reads of a JSON-RPC request.
type rpcCall struct {
	Method string `json:"method"`
	Params struct {
		Name      string `json:"name"`
		Arguments struct {
			Operation string `json:"operation"`
		} `json:"arguments"`
	} `json:"params"`
}

// guard runs before the MCP server on every request: it refuses a batch,
// gives the call its budget of operations and holds a transfer slot for a
// call that carries a file. The endpoint is stateless, so it opens no
// stream of its own messages (GET) and ends no session (DELETE): those
// are 405, as Streamable HTTP asks.
func guard(next http.Handler, o *Ops) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "the endpoint is stateless: it takes POST alone", http.StatusMethodNotAllowed)
			return
		}
		r = r.WithContext(withBudget(r.Context(), o.maxCalls))
		raw, err := io.ReadAll(io.LimitReader(r.Body, maxPeek+1))
		if err != nil {
			http.Error(w, "unreadable request", http.StatusBadRequest)
			return
		}
		// MCP 2025-06-18 removed JSON-RPC batches; one request is one call,
		// with one budget and at most one transfer slot. A peek of only
		// whitespace is refused too, so padding cannot hide a batch.
		switch t := bytes.TrimLeft(raw, " \t\r\n"); {
		case len(t) == 0:
			http.Error(w, "the request is empty or begins with too much whitespace", http.StatusBadRequest)
			return
		case t[0] == '[':
			http.Error(w, "batching is not supported", http.StatusBadRequest)
			return
		}
		r.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(bytes.NewReader(raw), r.Body), r.Body}
		call, read := peek(raw)
		if !read || o.carriesFile(call) {
			select {
			case o.transfers <- struct{}{}:
				defer func() { <-o.transfers }()
			case <-r.Context().Done():
				http.Error(w, "too many file transfers at once; try again", http.StatusServiceUnavailable)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// carriesFile: the tools that move a file, and call_api of an operation
// that takes or answers one.
func (o *Ops) carriesFile(call rpcCall) bool {
	if call.Method != "tools/call" {
		return false
	}
	if call.Params.Name == "call_api" {
		return o.byName[call.Params.Arguments.Operation].transfer
	}
	return slices.Contains([]string{"upload_file", "get_file"}, call.Params.Name)
}

func (o *Ops) allowsAll(ctx context.Context, needs []string) bool {
	for _, n := range needs {
		if !o.callable(ctx, o.byName[n]) {
			return false
		}
	}
	return true
}

// peek reads the call of a request, failing closed: a body over maxPeek
// or one it cannot decode counts as unread, so it takes a transfer slot.
// It matches names regardless of case, as the SDK's decoder may, and
// refuses duplicate names and invalid UTF-8 (encoding/json/v2), so no
// body reads as a call without a file here and as one with a file there.
func peek(raw []byte) (rpcCall, bool) {
	var call rpcCall
	if len(raw) > maxPeek || json.Unmarshal(raw, &call, json.MatchCaseInsensitiveNames(true)) != nil {
		return rpcCall{}, false
	}
	return call, true
}
