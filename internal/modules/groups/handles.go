// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package groups

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// insertFree inserts g under the first free handle its name gives.
func insertFree(ctx context.Context, tx Store, g *Group) error {
	base := handleOf(g.DisplayName)
	for n := 1; n <= 9; n++ {
		g.Handle = base
		if n > 1 {
			g.Handle = base[:min(len(base), 37)] + "-" + strconv.Itoa(n)
		}
		err := tx.Insert(ctx, *g)
		if !errors.Is(err, identity.ErrConflict) || strings.Contains(err.Error(), "externalId") {
			return err
		}
	}
	return fmt.Errorf("%w: displayName: other groups have the handles it gives", identity.ErrConflict)
}

var notHandle = regexp.MustCompile(`[^a-z0-9._-]+`)

// handleOf is a group's handle made of its name: lower case, other
// characters as "-", a letter or digit first, at most 40 characters.
func handleOf(name string) string {
	h := strings.Trim(notHandle.ReplaceAllString(strings.ToLower(name), "-"), "-._")
	h = strings.TrimRight(h[:min(len(h), 40)], "-._")
	if h == "" || slices.Contains(reservedHandles, h) {
		h = "group-" + h
	}
	return strings.TrimRight(h[:min(len(h), 40)], "-._")
}
