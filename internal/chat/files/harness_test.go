// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package files_test

import (
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/chat/messages"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
)

// core is chat's service under a name of its own, so service can embed it
// beside the part's.
type core = chat.Service

// harness is chat's stack with files on its fakes; service is the core
// and the part as one.
type harness struct {
	*chattest.Stack
	service struct {
		*core
		*files.Service
	}
}

func newHarness(t *testing.T, opts ...files.Option) *harness {
	h := &harness{Stack: chattest.NewStack(t)}
	h.service.core, h.service.Service = h.Service, files.New(h.Service, h.Store, opts...)
	return h
}

// on builds the core and the part anew on blobs, with the stack's store,
// accounts and clock.
func (h *harness) on(blobs chat.BlobStore, opts ...files.Option) {
	h.T.Helper()
	c := chat.NewService(h.Store, h.Accounts, blobs, chat.WithClock(func() time.Time { return h.Now }))
	h.service.core, h.service.Service = c, files.New(c, h.Store, opts...)
	h.Messages = messages.New(c, h.Store)
}
