// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api/apitest"
)

// A call that carries a file waits for a transfer slot; one whose
// caller gives up meanwhile never reaches the MCP server.
func TestAFileCallWaitsForATransferSlot(t *testing.T) {
	o := newOps(nil, nil, Settings{MaxTransfers: 1, MaxCalls: 1})
	reached := 0
	h := guard(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached++ }), o)
	call := func(ctx context.Context, body string) int {
		w := httptest.NewRecorder()
		apitest.Validated(t, h, "/api/v1").ServeHTTP(w, httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/mcp", strings.NewReader(body)))
		return w.Code
	}
	file := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_file","arguments":{"file_id":"x"}}}`
	o.transfers <- struct{}{} // another transfer holds the only slot
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if code := call(gone, file); code != http.StatusServiceUnavailable || reached != 0 {
		t.Errorf("without a slot: %d, reached %d", code, reached)
	}
	if call(t.Context(), `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read_thread","arguments":{}}}`); reached != 1 {
		t.Error("a call without a file waited for a slot")
	}
	<-o.transfers
	if call(t.Context(), file); reached != 2 || len(o.transfers) != 0 {
		t.Errorf("with a slot: reached %d, slots held %d", reached, len(o.transfers))
	}
}

// What a call keeps of an answer stops at its limit, however much the
// operation writes.
func TestAnAnswerIsKeptUpToItsLimit(t *testing.T) {
	rec := &recorder{header: http.Header{}, limit: 1 << 10}
	for range 100 {
		_, _ = rec.Write(make([]byte, 512))
	}
	if rec.Body.Len() > 1<<10 || !rec.over {
		t.Errorf("kept %d bytes of 50 KiB, over %v", rec.Body.Len(), rec.over)
	}
}

// A body the endpoint cannot read for certain takes a slot: duplicate
// names, invalid UTF-8, names in another case, more than it peeks.
func TestABodyThatDoesNotDecodeTakesASlot(t *testing.T) {
	for name, body := range map[string]string{
		"duplicate names": `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read_thread","name":"get_file","arguments":{}}}`,
		"invalid UTF-8":   "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"tools/call\",\"params\":{\"name\":\"get_file\xff\"}}",
		"not JSON":        `{"method":"tools/call",`,
		"too large":       `{"method":"tools/call","x":"` + strings.Repeat("a", maxPeek) + `"}`,
	} {
		if _, read := peek([]byte(body)); read {
			t.Errorf("%s: read as a call", name)
		}
	}
	if call, read := peek([]byte(`{"METHOD":"tools/call","Params":{"NAME":"get_file"}}`)); !read || call.Params.Name != "get_file" {
		t.Errorf("names in another case: %+v %v", call, read)
	}
	o := newOps(nil, nil, Settings{MaxTransfers: 1, MaxCalls: 1})
	o.transfers <- struct{}{}
	h := guard(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("reached the server without a slot") }), o)
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	w := httptest.NewRecorder()
	apitest.Validated(t, h, "/api/v1").ServeHTTP(w, httptest.NewRequestWithContext(gone, http.MethodPost, "/api/v1/mcp",
		strings.NewReader(`{"method":"tools/call","params":{"name":"read_thread","name":"get_file"}}`)))
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("duplicate names without a slot: %d, want 503", w.Code)
	}
}

// A batch is refused, padded with whitespace too: each call must take
// its own budget and slot.
func TestABatchIsRefused(t *testing.T) {
	o := newOps(nil, nil, Settings{MaxTransfers: 1, MaxCalls: 1})
	h := guard(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("a batch reached the server") }), o)
	batch := `[{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_file"}},` +
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"get_file"}}]`
	for name, c := range map[string]struct{ body, want string }{
		"batch":        {" " + batch, "batching is not supported"},
		"padded batch": {strings.Repeat(" ", maxPeek+1) + batch, "too much whitespace"},
		"empty":        {"", "empty"},
	} {
		w := httptest.NewRecorder()
		apitest.Validated(t, h, "/api/v1").ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/mcp", strings.NewReader(c.body)))
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
}

// The budget holds when operations spend it at once.
func TestTheBudgetHoldsUnderConcurrency(t *testing.T) {
	ctx := withBudget(t.Context(), 20)
	var spent atomic.Int32
	var wg sync.WaitGroup
	for range 100 {
		wg.Go(func() {
			if spend(ctx) == nil {
				spent.Add(1)
			}
		})
	}
	wg.Wait()
	if spent.Load() != 20 {
		t.Errorf("%d operations spent a budget of 20", spent.Load())
	}
}
