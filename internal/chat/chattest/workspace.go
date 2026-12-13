// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

import (
	"context"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Workspace is a fake of chat.Workspace whose rules a test changes.
type Workspace struct{ W identity.Workspace }

// Workspace implements chat.Workspace.
func (w *Workspace) Workspace(context.Context) (identity.Workspace, error) { return w.W, nil }

// OpenWorkspace is a workspace where everyone creates channels and the
// files per message follow chat's defaults; notifyAll is how many members
// a channel has at most that its members may notify at once.
func OpenWorkspace(notifyAll int) *Workspace {
	return &Workspace{W: identity.Workspace{
		TimeZone: "UTC", ChannelCreation: identity.WhoEveryone, NotifyAllMembers: notifyAll,
		MaxUploadSize: chat.MaxAttachmentSize, MaxAttachments: chat.MaxAttachments,
	}}
}
