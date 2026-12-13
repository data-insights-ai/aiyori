// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// A key follows at most MaxFollowsPerKey answers at once (one here): a
// request past it is refused before it posts anything, so the agent may
// send it again without posting twice, and another key is not held up.
func TestABusyKeyIsRefusedBeforeItPosts(t *testing.T) {
	f := newFake(t, []step{{state: api.AnswerStateWriting, text: "Thinking"}}, nil)
	f.posts = make(chan struct{}, 4)
	h := endpoints(t, f)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		body := `{"threadId":"t","runId":"r","messages":[{"role":"user","content":"Think long"}]}`
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/ag-ui/assistants/"+f.assistant.String(), strings.NewReader(body))
		h.ServeHTTP(httptest.NewRecorder(), req)
	}()
	defer func() { cancel(); <-done }()
	<-f.posts // the run holds the key's follow
	out := rpc(t, h, f.assistant, "1.0", "SendMessage", message("Hi", "", "", nil))
	if out.Error == nil || !strings.Contains(out.Error.Message, "nothing was posted") || len(f.posted) != 1 {
		t.Fatalf("a busy key: %+v, posted %d", out.Error, len(f.posted))
	}
	f.mu.Lock()
	f.key, f.script = uuid.NewV7(), plainAnswer
	f.mu.Unlock()
	other := rpc(t, h, f.assistant, "1.0", "SendMessage", message("Hi", "", "", nil))
	if other.Error != nil || other.Result.Task.Status.State != "TASK_STATE_COMPLETED" {
		t.Errorf("another key: %+v", other)
	}
}
