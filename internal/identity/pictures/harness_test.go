// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package pictures_test

import (
	"slices"
	"testing"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/pictures"
)

// harness is identity's core with its pictures, avatars kept in blobs.
type harness struct {
	*identitytest.Stack
	pictures *pictures.Service
	blobs    *membackend.Backend
}

func newHarness(t *testing.T, opts ...identity.Option) *harness {
	t.Helper()
	blobs := membackend.New()
	stack := identitytest.NewStack(t, append([]identity.Option{identity.WithAvatars(blobs)}, opts...)...)
	return &harness{Stack: stack, pictures: pictures.New(stack.Service, stack.Store), blobs: blobs}
}

// changes are the events of the store but the account.created of the
// accounts a test signs up and their passkeys' notices.
func changes(h *harness) []identity.Event {
	return slices.DeleteFunc(h.Store.Events(), func(e identity.Event) bool {
		return e.Type == identity.AccountCreated || e.Type == identity.NoticeCreated || e.Type == identity.InvitesChanged
	})
}
