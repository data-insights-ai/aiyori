// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package statistics_test

import (
	"context"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/statistics"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// core is chat's service under a name of its own, so service can embed it
// beside the part's.
type core = chat.Service

// harness is chat's stack in the time zone UTC with the statistics on its
// fakes; service is the core and the part as one.
type harness struct {
	*chattest.Stack
	service struct {
		*core
		*statistics.Service
	}
}

// utc is a workspace in UTC.
type utc struct{}

func (utc) Workspace(context.Context) (identity.Workspace, error) {
	return identity.Workspace{TimeZone: "UTC", ChannelCreation: identity.WhoEveryone,
		MaxUploadSize: chat.MaxAttachmentSize, MaxAttachments: chat.MaxAttachments}, nil
}

func newHarness(t *testing.T) *harness {
	h := &harness{Stack: chattest.NewStack(t, chat.WithWorkspace(utc{}))}
	h.service.core, h.service.Service = h.Service, statistics.New(h.Service, h.Store, h.Accounts)
	return h
}
