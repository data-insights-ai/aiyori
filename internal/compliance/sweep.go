// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compliance

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/notify/inbox"
)

// Swept counts what one sweep removed, by what it was: the core's
// messages and notifications, and what each part reports.
type Swept = module.Removed

// Sweep applies the retention policies once: it finishes interrupted
// deletions, removes the messages and notifications the workspace and
// each channel no longer keep (but what legal holds cover, which chat
// asks them itself), lets the purge take what holds kept of deleted
// messages none covers any more, prunes chat's changes (ADR 0032), and asks every part to apply the same expiries and its own periods. A
// failing step does not stop the others; their errors come back
// together. It checks no caller; the api runs it on its own. The audit
// log's retention is the operator's audit-cut and audit-prune, not this.
func (s *Service) Sweep(ctx context.Context) (Swept, error) {
	out := Swept{}
	errs := []error{s.resumeErasures(ctx)}
	p, err := s.deps.Store.Policy(ctx)
	if err != nil {
		return out, errors.Join(append(errs, err)...)
	}
	now := s.now()
	read, all := p.notifications()
	n, err := s.deps.Notifications.Prune(ctx, inbox.Retention{Read: days(read), All: days(all)})
	out["notifications"] += n
	errs = append(errs, err)
	expiries, err := s.expiries(ctx, p, now)
	errs = append(errs, err)
	for _, e := range expiries {
		n, err := s.deps.Chats.ExpireMessages(ctx, e)
		out["messages"] += n
		errs = append(errs, err)
		if e.Channel != (uuid.UUID{}) {
			n, err := s.deps.Notifications.PruneChannel(ctx, e.Channel, e.Before)
			out["notifications"] += n
			errs = append(errs, err)
		}
	}
	n, err = s.deps.Chats.ReleaseUnheld(ctx)
	out["releasedFromHolds"] += n
	errs = append(errs, err)
	n, err = s.deps.Chats.PruneChanges(ctx)
	out["changes"] += n
	errs = append(errs, err)
	errs = append(errs, s.retainParts(ctx, module.Retention{Now: now, Expiries: expiries}, out))
	return out, errors.Join(errs...)
}

// expiries are the messages the sweep removes: the workspace's period and
// each channel's own shorter one.
func (s *Service) expiries(ctx context.Context, p Policy, now time.Time) ([]records.Expiry, error) {
	var out []records.Expiry
	if p.MessageDays > 0 {
		out = append(out, records.Expiry{Before: now.Add(-days(p.MessageDays))})
	}
	policies, err := s.deps.Store.ChannelPolicies(ctx)
	for _, cp := range policies {
		out = append(out, records.Expiry{Before: now.Add(-days(cp.MessageDays)), Channel: cp.ChannelID})
	}
	return out, err
}

// retainParts asks every part to apply the retention, adding what each
// removed to out.
func (s *Service) retainParts(ctx context.Context, r module.Retention, out Swept) error {
	var errs []error
	for _, part := range s.deps.Parts {
		if part.Retain == nil {
			continue
		}
		removed, err := part.Retain(ctx, r)
		for what, n := range removed {
			out[what] += n
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("retention of %s: %w", part.Module, err))
		}
	}
	return errors.Join(errs...)
}

func days(n int) time.Duration { return time.Duration(n) * Day }
