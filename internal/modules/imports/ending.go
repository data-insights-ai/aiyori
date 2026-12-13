// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package imports

import (
	"context"
	"errors"
	"strconv"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/mattermost"
)

// Fail ends a run on a failure of its archive or its age: it saves the
// state, tells the admins and closes the run.
func (s *Service) Fail(ctx context.Context, r Run, failure Failure) error {
	state := r.State
	now := s.p.Now()
	r.FinishedAt, r.State, r.Failure, r.UpdatedAt = &now, StateFailed, failure, now
	changed := false
	err := s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		current, err := tx.RunForUpdate(ctx, r.ID)
		if err != nil || current.State != state {
			return err
		}
		changed = true
		if err := tx.SaveRun(ctx, r); err != nil {
			return err
		}
		return s.Updated(ctx, tx, r.ID)
	})
	if err != nil || !changed {
		return err
	}
	return s.Close(ctx, r)
}

// Close deletes the archive and the people of a run that ended, whose
// objects keep where each went, and writes its one audit entry, with its
// state and counts, never content.
func (s *Service) Close(ctx context.Context, r Run) error {
	if err := errors.Join(mattermost.DeleteArchive(ctx, s.p.Blobs, r.ID, r.JSONLSize), s.p.Mapping.Forget(ctx, r.ID)); err != nil {
		return err
	}
	r.Archived, r.JSONLSize, r.JSONLCopied, r.Offset = false, 0, false, 0
	if err := s.p.Store.SaveRun(ctx, r); err != nil {
		return err
	}
	e := audit.Entry{Action: audit.ImportFinished, Target: "imports/" + r.ID.String(), Details: details(r)}
	if r.CreatedBy != nil {
		e.Actor = *r.CreatedBy
	}
	if r.State == StateFailed {
		e.Outcome = audit.OutcomeFailure
	}
	s.p.Audit.Record(ctx, e)
	return nil
}

func details(r Run) map[string]string {
	c := r.Counts
	d := map[string]string{"state": string(r.State), "lines": strconv.Itoa(r.LinesDone)}
	if r.Failure != "" {
		d["failure"] = string(r.Failure)
	}
	for k, v := range map[string]int{
		"people": c.People, "matched": c.Matched, "bots": c.Bots, "channels": c.Channels, "conversations": c.Conversations,
		"messages": c.Messages, "reactions": c.Reactions, "pins": c.Pins, "saved": c.Saved, "files": c.Files,
		"emoji": c.Emoji, "skipped": c.Skipped, "unresolvedMentions": c.UnresolvedMentions,
	} {
		d[k] = strconv.Itoa(v)
	}
	return d
}
