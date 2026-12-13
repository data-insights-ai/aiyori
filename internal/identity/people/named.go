// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package people

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Named finds the accounts a search's from: names (search.Names), with one
// read of the accounts: those, enabled or not, with a word of the display
// name starting with one of names, ignoring case; "_", "." and "-" in a
// name stand for spaces, so from:@ada_love finds "Ada Lovelace". Disabled
// accounts count, because their messages stay. The caller must be signed
// in, as for Directory.
func (s *Service) Named(ctx context.Context, names []string) ([]uuid.UUID, error) {
	if _, err := identity.PrincipalFrom(ctx); err != nil {
		return nil, err
	}
	spaces := strings.NewReplacer("_", " ", ".", " ", "-", " ")
	var wanted []string
	for _, name := range names {
		if w := strings.ToLower(strings.TrimSpace(spaces.Replace(name))); w != "" {
			wanted = append(wanted, " "+w)
		}
	}
	if len(wanted) == 0 {
		return nil, nil
	}
	users, err := s.store.ListUsers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list accounts: %w", err)
	}
	var out []uuid.UUID
	for _, u := range users {
		display := " " + strings.ToLower(u.DisplayName)
		if slices.ContainsFunc(wanted, func(w string) bool { return strings.Contains(display, w) }) {
			out = append(out, u.ID)
		}
	}
	return out, nil
}
