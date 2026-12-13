// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sharestest

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// People names accounts from a map and knows no group.
type People map[uuid.UUID]string

// DirectoryEntries implements shares.People.
func (p People) DirectoryEntries(_ context.Context, ids []uuid.UUID) ([]identity.Person, error) {
	var out []identity.Person
	for _, id := range ids {
		if name, ok := p[id]; ok {
			out = append(out, identity.Person{ID: id, DisplayName: name})
		}
	}
	return out, nil
}

// GroupNames implements shares.GroupNames: it knows no group.
func (People) GroupNames(context.Context, []uuid.UUID) (map[uuid.UUID]string, error) {
	return map[uuid.UUID]string{}, nil
}

// Workspace is a workspace of this name, with link previews on.
type Workspace string

// Workspace implements shares.Workspace.
func (w Workspace) Workspace(context.Context) (identity.Workspace, error) {
	return identity.Workspace{Name: string(w), LinkPreviews: true}, nil
}

// Authors are the people who turned previews of their links off.
type Authors map[uuid.UUID]bool

// LinkPreviewsOf implements shares.Authors.
func (a Authors) LinkPreviewsOf(_ context.Context, id uuid.UUID) (bool, error) { return !a[id], nil }
