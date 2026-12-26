// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/engine"
)

const (
	// CommitLimiter is the api's keyed limiter of the commits each person
	// sends.
	CommitLimiter = "document-commits"
	// CommitsPerMinute is how many it lets through.
	CommitsPerMinute = 600
	// commitCost is how much applying time counts as one commit more, and
	// maxCost how many one commit counts as at most.
	commitCost = 50 * time.Millisecond
	maxCost    = 20
	// commitWeight is how many bytes of steps count as one commit more, so
	// large commits fill the database no faster than many small ones.
	commitWeight = 16 << 10
	// maxTries is how often a commit is worked out anew because another
	// came first, before its sender is asked to catch up itself.
	maxTries = 5
	// commitPage is how many commits one read answers at most.
	commitPage = 200
	// commitsBytes ends a read of commits once their steps reach it, however
	// few they are: decoded they take many times that.
	commitsBytes = 2 << 20
	// exportPage is how many of a person's commits their export reads at once.
	exportPage = 8
)

// Send applies a commit to a document and answers it as stored. It is
// worked out before the transaction, which only stores it if no other came
// first, so nobody waits for a slow one.
func (s *Service) Send(ctx context.Context, id uuid.UUID, in NewCommit) (Commit, error) {
	p, err := s.maySend(ctx, id, in)
	if err != nil {
		return Commit{}, err
	}
	pol, err := s.effective(ctx)
	if err != nil {
		return Commit{}, err
	}
	err = errMoved
	for try := 0; try < maxTries && errors.Is(err, errMoved); try++ {
		var c Commit
		if c, err = s.try(ctx, p.UserID, id, in, pol.Limits, nil); err == nil {
			return c, nil
		}
	}
	if !errors.Is(err, errMoved) && !errors.Is(err, ErrBehind) {
		return Commit{}, err
	}
	// The same commit, sent before, may have got in meanwhile: the client
	// would send its steps once more in a new one.
	if known, e := s.store.CommitByRef(ctx, id, in.Ref); e == nil && known.By == p.UserID {
		return known, nil
	}
	return Commit{}, ErrBehind
}

// maySend is the caller, once they may send the commit now.
func (s *Service) maySend(ctx context.Context, id uuid.UUID, in NewCommit) (identity.Principal, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return p, err
	}
	if _, err := s.editable(ctx, id); err != nil {
		return p, err
	}
	if err := s.byHand(ctx, p.UserID); err != nil {
		return p, err
	}
	if err := checkSchema(in.Schema); err != nil {
		return p, err
	}
	if in.Ref == (uuid.UUID{}) || in.Version < 0 {
		return p, fmt.Errorf("%w: a commit names its version and an id of its own", ErrInvalidInput)
	}
	return p, s.count(ctx, p.UserID, 1)
}

// try is one attempt of Send; errMoved when another commit came first.
// first, when not nil, runs in the transaction before the commit is stored
// and answers events to emit with it.
func (s *Service) try(
	ctx context.Context, by, id uuid.UUID, in NewCommit, l Limits, first func(context.Context, Store, Commit) ([]Event, error),
) (Commit, error) {
	start := time.Now()
	known, err := s.store.CommitByRef(ctx, id, in.Ref)
	if err == nil {
		if known.By != by {
			return Commit{}, fmt.Errorf("%w: the ref is another commit's", ErrConflict)
		}
		return known, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return Commit{}, err
	}
	d, tree, err := s.read(ctx, id)
	if err != nil {
		return Commit{}, err
	}
	since, err := s.since(ctx, d, in.Version)
	if err != nil {
		return Commit{}, err
	}
	c, state, err := s.apply(ctx, start, by, d, tree, since, in, l)
	if err != nil {
		return Commit{}, err
	}
	err = s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		var events []Event
		if first != nil {
			// The document before its edits, as every other change locks them.
			err := tx.Lock(ctx, id)
			if err != nil {
				return err
			}
			if events, err = first(ctx, tx, c); err != nil {
				return err
			}
		}
		stored, err := tx.Append(ctx, c, state)
		if err != nil {
			return err
		}
		if !stored {
			return errMoved
		}
		return emit(ctx, tx, append(events, Event{ChannelID: d.ChannelID, DocumentID: id, Version: c.Version, Change: TextMoved}))
	})
	return c, err
}

// noting stores what a commit changed beside it, in its transaction.
type noting func(ctx context.Context, tx Store, c Commit, places []Range, text jsontext.Value) error

// swap makes swaps on d, whose text is tree, as a commit of by that tells
// of events too; errMoved when another came first. A change that changes nothing is no commit.
func (s *Service) swap(
	ctx context.Context, by uuid.UUID, d Document, tree engine.Doc, swaps []engine.Swap, as NewCommit, l Limits, note noting, events ...Event,
) (Commit, error) {
	steps, made, err := tree.Swapped(swaps)
	if err != nil {
		return Commit{}, planError(err)
	}
	if steps == nil {
		return Commit{}, nil
	}
	as.Version, as.Schema, as.Steps = d.Version, SchemaVersion, steps
	return s.try(ctx, by, d.ID, as, l, func(ctx context.Context, tx Store, c Commit) ([]Event, error) {
		if c.Version != d.Version+1 {
			return nil, errMoved // the swaps were worked out on an older text
		}
		if note == nil {
			return events, nil
		}
		places, text, err := stored(made)
		if err != nil {
			return nil, err
		}
		return events, note(ctx, tx, c, places, text)
	})
}

func stored(swaps []engine.Swap) ([]Range, jsontext.Value, error) {
	places := make([]Range, len(swaps))
	for i, s := range swaps {
		places[i] = s.At
	}
	text, err := engine.WriteSwaps(swaps)
	return places, text, err
}

func emit(ctx context.Context, tx Store, events []Event) error {
	for _, e := range events {
		if err := tx.Emit(ctx, e); err != nil {
			return err
		}
	}
	return nil
}

// apply moves in over since and applies it to tree, the document d. The
// time since start and its size count against the sender's rate also when
// it is refused.
func (s *Service) apply(
	ctx context.Context, start time.Time, by uuid.UUID, d Document, tree engine.Doc, since []jsontext.Value, in NewCommit, l Limits,
) (Commit, State, error) {
	next, steps, err := tree.Commit(ctx, since, in.Steps, s.engineLimits(l))
	if limited := s.charge(ctx, by, start, len(in.Steps)); limited != nil {
		return Commit{}, State{}, limited
	}
	if err != nil {
		return Commit{}, State{}, commitError(err)
	}
	raw, err := next.JSON()
	if err != nil {
		return Commit{}, State{}, fmt.Errorf("documents: write the document: %w", err)
	}
	c := Commit{DocumentID: d.ID, Version: d.Version + 1, Ref: in.Ref, Steps: steps, By: by, At: s.now(), Cause: in.Cause}
	return c, State{Schema: SchemaVersion, Tree: raw}, nil
}

// charge counts what took since start and had size bytes against the
// sender's rate. The next one is refused past it: this is worked out.
func (s *Service) charge(ctx context.Context, by uuid.UUID, start time.Time, size int) error {
	err := s.count(ctx, by, costOf(time.Since(start), size))
	if errors.Is(err, ErrTooMany) {
		return nil
	}
	return err
}

// commitError is what the engine says of a commit, for its sender.
func commitError(err error) error {
	switch {
	case errors.Is(err, engine.ErrBehind):
		return ErrBehind
	case errors.Is(err, engine.ErrRefused):
		return fmt.Errorf("%w: %w", ErrInvalidInput, err)
	}
	return err
}

// planError is what the engine says of an edit, for the caller.
func planError(err error) error {
	if errors.Is(err, engine.ErrRefused) {
		return commitError(err)
	}
	if changed, ok := errors.AsType[*engine.ErrChanged](err); ok {
		return fmt.Errorf("%w: %s", ErrChanged, strings.Join(changed.Blocks, ", "))
	}
	return err
}

func (s *Service) engineLimits(l Limits) engine.Limits {
	return engine.Limits{
		Bytes: l.StateBytes, Blocks: l.Blocks, Commit: l.CommitBytes,
		LiveBlock: s.live.check, LiveBlocks: MaxLiveBlocks, MostLive: s.live.most,
	}
}

// costOf is how many commits more one counts as that took this long and
// has this many bytes of steps.
func costOf(took time.Duration, size int) int {
	return min(maxCost, int(took/commitCost)+size/commitWeight)
}

// since are the steps of every commit after version up to d's; ErrBehind
// when they are too many or too large to move over.
func (s *Service) since(ctx context.Context, d Document, version int) ([]jsontext.Value, error) {
	behind := d.Version - version
	switch {
	case behind < 0:
		return nil, fmt.Errorf("%w: the document has no version %d yet", ErrInvalidInput, version)
	case behind == 0:
		return nil, nil
	case behind > MaxBehind:
		return nil, ErrBehind
	}
	commits, err := s.store.Commits(ctx, d.ID, version, behind, commitsBytes)
	if err != nil {
		return nil, err
	}
	if len(commits) < behind {
		return nil, ErrBehind // kept no longer, or too large
	}
	out := make([]jsontext.Value, len(commits))
	for i, c := range commits {
		out[i] = c.Steps
	}
	return out, nil
}

// count takes n commits from the person's minute.
func (s *Service) count(ctx context.Context, person uuid.UUID, n int) error {
	if s.commits == nil {
		return nil
	}
	for range n {
		ok, _, err := s.commits.Allow(ctx, person.String())
		if err != nil {
			return err
		}
		if !ok {
			return ErrTooMany
		}
	}
	return nil
}

// Commits lists up to limit commits, fewer when they are large, after a version for a caller who reads
// the document, and whether others follow; ErrBehind when the one after it
// is no longer kept.
func (s *Service) Commits(ctx context.Context, id uuid.UUID, after, limit int) ([]Commit, bool, error) {
	d, _, err := s.readable(ctx, id)
	if err != nil {
		return nil, false, err
	}
	if after > d.Version || after < 0 {
		return nil, false, fmt.Errorf("%w: the document has no version %d", ErrInvalidInput, after)
	}
	commits, err := s.store.Commits(ctx, id, after, min(max(limit, 1), commitPage), commitsBytes)
	if err != nil {
		return nil, false, err
	}
	if len(commits) == 0 {
		if after < d.Version {
			return nil, false, ErrBehind
		}
		return nil, false, nil
	}
	return commits, commits[len(commits)-1].Version < d.Version, nil
}

// titleBack gives the document that a failed Rewrite named its title from
// before, while it still has the one the rewrite gave it: ErrNotUndone
// otherwise. A document someone wrote in meanwhile is returned as zero, as
// it is not as the rewrite left it.
func (s *Service) titleBack(ctx context.Context, named Document, title string) (Document, error) {
	var back Document
	err := s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := tx.Lock(ctx, named.ID); err != nil {
			return err
		}
		now, err := tx.Document(ctx, named.ID)
		if err != nil {
			return err
		}
		if now.Title != named.Title {
			return fmt.Errorf("%w: it was renamed", ErrConflict)
		}
		d, err := tx.Rename(ctx, named.ID, title, named.UpdatedBy, s.now())
		if err != nil {
			return err
		}
		if now.UpdatedAt.Equal(named.UpdatedAt) {
			back = d
		}
		return tx.Emit(ctx, d.event(Renamed))
	})
	if err != nil {
		return Document{}, errors.Join(ErrNotUndone, err)
	}
	return back, nil
}
