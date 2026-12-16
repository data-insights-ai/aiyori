// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package push

import (
	"context"
	"encoding/json/v2"
	"strconv"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// foldReactions waits with the push of new reactions to a person's
// message until the end of its fold window (delivery.ReactionFold), so
// the reactions of a few minutes go as one push, which names the latest
// reactor; it goes then while the entry is still unread (Delayed), once
// per message and window (ClaimPush on Fold), attending or not. Each new
// reaction replaces the entry under a new id, so the jobs of the earlier
// ones find theirs gone and only the latest pushes. Without
// the job queue it goes at once, once per window all the same.
func (s *Service) foldReactions(ctx context.Context, p push) error {
	c, err := s.Store.ChoiceOf(ctx, p.RecipientID)
	if err != nil || !c.Push {
		s.droppedIf(ctx, err == nil, p, reasonOff)
		return err
	}
	end := p.CreatedAt.Truncate(delivery.ReactionFold).Add(delivery.ReactionFold)
	p.Fold = notify.DerivedID(p.MessageID, "push "+strconv.FormatInt(end.Unix(), 10), p.RecipientID)
	if s.Later == nil {
		return s.sendPush(ctx, p)
	}
	payload, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return s.Later.Schedule(ctx, end, payload)
}
