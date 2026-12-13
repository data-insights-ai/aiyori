// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package steps works an import's run a step at a time: it copies the
// JSONL file out of the archive, learns its teams and bots, and makes each
// line a person, a channel, a conversation or a message through identity
// and chat. The service (imports.Service) starts, saves and ends runs; a
// job (jobs.Worker) calls Step.
package steps

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/imports"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/mattermost"
)

// Bounds of a step: the teams and bots a run lists, the oldest time a
// line may hold (2000-01-01 UTC, before Mattermost) and how far past the
// upload (clockSkew): older or later times are crafted, and would order
// messages ahead of new ones; how much of a file is read to detect its
// type, and how often a step saves how far it came.
const (
	maxListed       = 1000
	earliest        = 946_684_800_000
	clockSkew       = 5 * time.Minute
	sniffSize       = 512
	checkpointLines = 500
)

// archiveError is a failure of the archive, which ends the import.
type archiveError struct{ failure imports.Failure }

func (e archiveError) Error() string { return "imports: archive: " + string(e.failure) }

// Steps works the runs of the service on its ports.
type Steps struct {
	svc      *imports.Service
	p        imports.Ports
	settings imports.Settings
}

// New returns the steps of svc, on the ports and settings it was built on.
func New(svc *imports.Service, p imports.Ports, s imports.Settings) *Steps {
	if p.Now == nil {
		p.Now = time.Now
	}
	return &Steps{svc: svc, p: p, settings: s}
}

// Step works one step of a run for at most the step budget, counted from
// its start, and queues the next step. A run first copies the JSONL file
// out of the archive, inflated (copyJSONL), then reads it twice from
// the byte where it stopped, saving how far it came every
// checkpointLines lines: to learn its teams and bots (analyzing), then,
// once an admin started it, to import. A step that fails is tried again by
// its job and goes on from the last checkpoint; what it made since is
// found by its key.
func (s *Steps) Step(ctx context.Context, id uuid.UUID) error {
	r, err := s.p.Store.Run(ctx, id)
	if errors.Is(err, imports.ErrNotFound) {
		return nil // deleted meanwhile
	}
	if err != nil || !r.State.Running() {
		return err
	}
	started := s.p.Now()
	deadline := started.Add(s.settings.StepBudget)
	arc, err := mattermost.OpenArchive(ctx, s.p.Blobs, r.ID, s.settings.MaxEntries, s.settings.MaxExpanded)
	if e, ok := errors.AsType[mattermost.ArchiveError](err); ok {
		return s.svc.Fail(ctx, r, imports.Failure(e.Failure))
	}
	if err != nil {
		return err
	}
	w := &worker{
		s: s, r: r, arc: arc,
		people: map[string]uuid.UUID{}, channels: map[string]uuid.UUID{}, nobody: map[string]bool{}, made: map[uuid.UUID]bool{}, ownable: map[uuid.UUID]bool{},
	}
	if r.State == imports.StateAnalyzing && !r.JSONLCopied {
		err = w.copyJSONL(ctx, started, deadline)
	} else {
		w.lines = mattermost.LinesOf(ctx, s.p.Blobs, r.ID, r.JSONLSize, r.Offset, r.LinesDone)
		err = w.run(ctx, deadline)
	}
	err = w.announce(ctx, err)
	if errors.Is(err, imports.ErrConfirm) {
		return w.pause(ctx)
	}
	if e, ok := errors.AsType[archiveError](err); ok {
		return s.svc.Fail(ctx, w.r, e.failure)
	}
	if mattermost.Changed(err) {
		return s.svc.Fail(ctx, w.r, imports.FailureArchiveChanged)
	}
	return err
}

// worker is one step of a run.
type worker struct {
	s        *Steps
	r        imports.Run
	arc      *mattermost.Archive
	lines    *mattermost.Lines
	counts   imports.Counts
	problems []imports.Problem
	// people and channels are the targets of usernames and channel names
	// this step looked up.
	people   map[string]uuid.UUID
	channels map[string]uuid.UUID
	// nobody are the mentioned names this step found no person of.
	nobody map[string]bool
	// made are the messages this step knows an import made: one that is
	// gone was deleted since, and stays gone.
	made map[uuid.UUID]bool
	// arrivals are the people analysis read since it last saved.
	arrivals []imports.Arrival
	// ownable are the accounts this step knows whether settings may come
	// to (ownable).
	ownable map[uuid.UUID]bool
	// statuses are those this step set a status for (StatusesImported).
	statuses []uuid.UUID
	// created are the channels this run created (ours), once read.
	created map[uuid.UUID]bool
}

func (w *worker) run(ctx context.Context, deadline time.Time) error {
	for {
		raw, err := w.lines.Next()
		switch {
		case errors.Is(err, io.EOF):
			return w.finish(ctx)
		case errors.Is(err, mattermost.ErrLineTooLong):
			w.problem(imports.SkipTooLong)
		case err != nil:
			return fmt.Errorf("read line %d: %w", w.lines.N()+1, err)
		default:
			if err := w.line(ctx, raw); err != nil {
				return err
			}
		}
		w.r.LinesDone, w.r.Offset = w.lines.N(), w.lines.Pos()
		if w.r.State == imports.StateAnalyzing && w.r.LinesDone > w.s.settings.MaxLines {
			return archiveError{imports.FailureTooManyLines}
		}
		past := w.s.p.Now().After(deadline)
		if w.lines.N()%checkpointLines == 0 || past {
			if err := w.save(ctx, past); err != nil || past {
				return err
			}
		}
	}
}

func (w *worker) line(ctx context.Context, raw []byte) error {
	l, err := mattermost.Decode(raw)
	if w.r.State == imports.StateAnalyzing {
		return w.analyze(l, err)
	}
	switch {
	case errors.Is(err, mattermost.ErrUnknownType):
		w.problem(imports.SkipUnknownType)
	case errors.Is(err, mattermost.ErrMalformed):
		w.problem(imports.SkipMalformed)
	case err != nil, !l.Within(earliest, w.r.CreatedAt.Add(clockSkew).UnixMilli()):
		w.problem(imports.SkipInvalid)
	default:
		return w.apply(ctx, l)
	}
	return nil
}

// analyze learns the archive's teams, bots and people;
// problems are reported once, by the import.
func (w *worker) analyze(l Line, err error) error {
	if w.lines.N() == 1 && (err != nil || l.Type != mattermost.TypeVersion || *l.Version != 1) {
		return archiveError{imports.FailureVersion}
	}
	if err == nil {
		w.learn(l)
	}
	return nil
}

// learn keeps what a line tells of the archive.
func (w *worker) learn(l Line) {
	switch {
	case l.Team != nil && len(w.r.Teams) < maxListed && !slices.ContainsFunc(w.r.Teams, func(t imports.Team) bool { return t.Name == l.Team.Name }):
		w.r.Teams = append(w.r.Teams, imports.Team{Name: l.Team.Name, DisplayName: l.Team.DisplayName})
	case l.Bot != nil && len(w.r.Bots) < maxListed && !slices.ContainsFunc(w.r.Bots, func(b imports.Bot) bool { return b.Username == l.Bot.Username }):
		w.r.Bots = append(w.r.Bots, imports.Bot{Username: l.Bot.Username, DisplayName: l.Bot.DisplayName})
	case l.User != nil:
		w.arrivals = append(w.arrivals, arrivalOf(*l.User))
	}
}

// Line is a decoded line of the export.
type Line = mattermost.Line

func (w *worker) problem(reason imports.Skip) {
	w.problems = append(w.problems, imports.Problem{Line: w.lines.N(), Reason: reason})
}

// problemNamed records a problem of something the line names, such as a
// mention: its name, never the line's text.
func (w *worker) problemNamed(reason imports.Skip, name string) {
	w.problems = append(w.problems, imports.Problem{Line: w.lines.N(), Reason: reason, Name: name})
}

// save writes how far the run came, its counts and problems, tells the
// admins and, with next, queues the next step. A run deleted or
// stopped meanwhile ends the step.
func (w *worker) save(ctx context.Context, next bool) error { return w.saveFrom(ctx, w.r.State, next) }

// saveFrom is save of a run that was in state from.
func (w *worker) saveFrom(ctx context.Context, from imports.State, next bool) error {
	if err := w.keepArrivals(ctx); err != nil {
		return err
	}
	return w.s.p.Store.InTx(ctx, func(ctx context.Context, tx imports.Store) error {
		current, err := tx.RunForUpdate(ctx, w.r.ID)
		if err != nil {
			return err
		}
		if current.State != from {
			return fmt.Errorf("%w: the run is %s", imports.ErrConflict, current.State)
		}
		if err := w.addProblems(ctx, tx); err != nil {
			return err
		}
		w.r.Counts.Add(w.counts)
		w.counts, w.problems = imports.Counts{}, nil
		w.r.UpdatedAt = w.s.p.Now()
		if err := tx.SaveRun(ctx, w.r); err != nil {
			return err
		}
		if next {
			return w.s.svc.Queue(ctx, tx, w.r.ID)
		}
		return w.s.svc.Updated(ctx, tx, w.r.ID)
	})
}

// finish ends a pass over the file: an analyzed archive is ready to
// start, an imported one done, its channels read up and its archive gone.
func (w *worker) finish(ctx context.Context) error {
	if w.r.State == imports.StateAnalyzing {
		if len(w.r.Teams) == 0 {
			return archiveError{imports.FailureNoTeam}
		}
		w.r.State, w.r.LinesTotal, w.r.LinesDone, w.r.Offset = imports.StateReady, w.r.LinesDone, 0, 0
		return w.saveFrom(ctx, imports.StateAnalyzing, false)
	}
	channels, err := w.s.p.Store.Targets(ctx, w.r.Namespace(), []string{imports.KindChannel, imports.KindDirect})
	if err != nil {
		return err
	}
	if err := w.s.p.Chats.FinishImport(ctx, channels); err != nil {
		return err
	}
	if err := w.end(ctx, imports.StateDone, ""); err != nil {
		return err
	}
	return w.s.svc.Close(ctx, w.r)
}

// pause stops an import that met an account a person was preselected
// for that is no longer an enabled member's: it is ready again, with its
// team, bots and progress, for an admin to confirm its people, and a
// start goes on from the line it stopped at.
func (w *worker) pause(ctx context.Context) error {
	w.r.State, w.r.Failure = imports.StateReady, imports.FailurePeopleChanged
	return w.saveFrom(ctx, imports.StateImporting, false)
}

// end saves the run in its last state.
func (w *worker) end(ctx context.Context, state imports.State, failure imports.Failure) error {
	now := w.s.p.Now()
	w.r.FinishedAt = &now
	prior := w.r.State
	w.r.State, w.r.Failure = state, failure
	if err := w.saveFrom(ctx, prior, false); err != nil {
		w.r.State = prior
		return err
	}
	return nil
}

// addProblems stores the step's problems and counts those new: the
// mentions left as text apart, since they skip nothing.
func (w *worker) addProblems(ctx context.Context, tx imports.Store) error {
	unresolved := func(p imports.Problem) bool { return p.Reason == imports.SkipUnresolvedMention }
	mentions, err := tx.AddProblems(ctx, w.r.ID, slices.DeleteFunc(slices.Clone(w.problems), func(p imports.Problem) bool { return !unresolved(p) }))
	if err != nil {
		return err
	}
	skipped, err := tx.AddProblems(ctx, w.r.ID, slices.DeleteFunc(slices.Clone(w.problems), unresolved))
	w.counts.Skipped, w.counts.UnresolvedMentions = skipped, mentions
	return err
}
