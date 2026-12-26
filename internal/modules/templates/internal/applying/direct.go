// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying

// The direct conversation with the template's assistant, which its `as`
// names: finding it again for an update, and who may open it.

import (
	"context"
	"errors"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
)

// direct is the caller's direct conversation with the template's
// assistant. The row names that of who applied it, which nobody else
// reads; for them it is where applying opened one: a row of 0.6.0 and before does not
// say so, but has a workflow without a channel, which posts there. Zero
// for one the new version names first, that is not there or that an API
// key may not look for: the update opens it once it writes (named).
func (s *Service) direct(ctx context.Context, u *updating, part AppliedPart, name string) (uuid.UUID, error) {
	theirs := u.applierID != u.from.AppliedBy
	named := theirs || slices.ContainsFunc(u.from.Parts, func(p AppliedPart) bool {
		return p.Kind == definition.KindWorkflow && p.Key == "" && p.ChannelID == uuid.UUID{}
	})
	if !theirs && part.Direct != (uuid.UUID{}) {
		return part.Direct, nil
	}
	if name == "" || !named {
		return uuid.UUID{}, nil
	}
	cctx, refused := as(ctx, identity.ScopeChatWrite)
	if refused != nil {
		return uuid.UUID{}, nil // the parts that need it are refused (compare)
	}
	c, err := s.p.NewChannels.FindDirect(cctx, []uuid.UUID{part.ID})
	if errors.Is(err, chat.ErrNotFound) {
		return uuid.UUID{}, nil
	}
	return c.ID, err
}

// opensDirect refuses a caller who may not open the direct conversation
// with the template's assistant that its `as` names (named), while it is
// not known.
func opensDirect(ctx context.Context, pl *plan) error {
	if name := directName(pl.def); name == "" || pl.known.Created[name] != (uuid.UUID{}) {
		return nil
	}
	_, refused := as(ctx, identity.ScopeChatWrite)
	return refused
}

// opensNamed refuses st to a caller who may not open the direct
// conversation it names (opensDirect).
func opensNamed(ctx context.Context, u *updating, st *step) error {
	if !definition.Refers(u.def.Parts[st.part.Index], directName(u.def)) {
		return nil
	}
	return opensDirect(ctx, &u.plan)
}

// directName is the assistant part's `as`, empty for none.
func directName(d definition.Definition) string {
	for _, m := range d.Parts {
		if m["kind"] == definition.KindAgent {
			as, _ := m["as"].(string)
			return as
		}
	}
	return ""
}
