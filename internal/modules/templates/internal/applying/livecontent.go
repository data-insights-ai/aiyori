// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying

// A workflow, a data set and a document as they are now, and writing them
// anew (live).

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

func (s *Service) liveWorkflow(ctx context.Context, st *step, part AppliedPart, l *live) error {
	wctx, err := as(ctx, identity.ScopeWorkflowWrite)
	if err != nil {
		return err
	}
	w, err := s.p.Workflows.Get(wctx, part.ID)
	if err != nil {
		return err
	}
	if w.Scope != scopeOf(st.part.Fields) || w.ChannelID != placeOf(st.part) {
		return fmt.Errorf("%w: the workflow is in another place", workflows.ErrConflict)
	}
	l.content.Name = w.Name
	if err := json.Unmarshal(w.Definition, &l.content.Definition); err != nil {
		return fmt.Errorf("decode workflow %s: %w", w.ID, err)
	}
	l.wanted = func(next Content) Content {
		if w.Personal() && numbered(w.Name, next.Name) {
			next.Name = w.Name // among the applier's own it got a number
		}
		return next
	}
	l.show = func(want Content) {
		st.preview.Workflow = &WorkflowPreview{Name: want.Name, Scope: w.Scope, Enabled: enabledWith(w, want), Definition: rawOf(want), Payers: []workflows.Payer{}}
	}
	l.refuses = func(want Content) error { return s.mayRewriteWorkflow(wctx, w, st, want) }
	l.write = func(ctx context.Context, want Content) (rewritten, error) { return s.rewriteWorkflow(ctx, w, st, want) }
	return nil
}

// numbered reports whether name is base, or base with a number after it.
func numbered(name, base string) bool {
	at := strings.LastIndex(name, " (")
	if at < 0 || !strings.HasSuffix(name, ")") {
		return name == base
	}
	n, err := strconv.Atoi(name[at+2 : len(name)-1])
	return name == base || err == nil && name == workflows.Numbered(base, n)
}

// enabledWith is whether w runs once it is want: as before, unless it
// fills a data set anew, which waits for a person as when it was applied.
func enabledWith(w workflows.Workflow, want Content) bool {
	return w.Enabled && !definition.Fills(map[string]any{"definition": want.Definition})
}

func rawOf(c Content) []byte {
	raw, _ := json.Marshal(c.Definition, json.Deterministic(true)) // read from JSON
	return raw
}

func (s *Service) mayRewriteWorkflow(ctx context.Context, w workflows.Workflow, st *step, want Content) error {
	if !w.Manageable {
		return workflows.ErrForbidden
	}
	r := workflows.Request{Scope: w.Scope, ChannelID: w.ChannelID, Name: want.Name, Definition: rawOf(want), WorkflowID: w.ID}
	name, err := s.p.Workflows.MayCreate(ctx, r)
	switch {
	case want.Name == w.Name: // its own is taken by itself
		if err != nil && !errors.Is(err, workflows.ErrNameTaken) {
			return err
		}
	case err != nil:
		return err
	default:
		r.Name, st.preview.Workflow.Name = name, name
	}
	v, err := s.p.Workflows.Validate(ctx, r)
	if err != nil {
		return err
	}
	st.preview.Workflow.Payers = v.Payers
	return holds(st, v)
}

func (s *Service) rewriteWorkflow(ctx context.Context, w workflows.Workflow, st *step, want Content) (rewritten, error) {
	wctx, err := as(ctx, identity.ScopeWorkflowWrite)
	if err != nil {
		return rewritten{}, err
	}
	enabled := enabledWith(w, want)
	ch := workflows.Change{Version: w.Version, Named: &w.Name, Name: &st.preview.Workflow.Name, Definition: rawOf(want)}
	if enabled != w.Enabled {
		ch.Enabled = &enabled
	}
	next, err := s.p.Workflows.Update(wctx, w.ID, ch)
	if err != nil {
		return rewritten{}, err
	}
	return rewritten{back: scoped(identity.ScopeWorkflowWrite, func(ctx context.Context) error { return s.workflowBack(ctx, w, next) })}, nil
}

// workflowBack writes w back over next, what an update made of it. That
// makes the caller its owner, and nothing gives a workflow back: what
// another person let run with their rights never runs with the caller's
// before someone enables it. One that was stopped since stays stopped.
func (s *Service) workflowBack(ctx context.Context, w, next workflows.Workflow) error {
	now, err := s.p.Workflows.Get(ctx, w.ID)
	if err != nil {
		return err
	}
	taken := next.OwnerID != w.OwnerID
	ch := workflows.Change{Version: next.Version, Named: &next.Name, Name: &w.Name, Definition: w.Definition}
	off := now.Enabled && (taken || now.OwnerID != next.OwnerID)
	switch {
	case off:
		ch.Enabled = new(false)
	case !taken && w.Enabled && !next.Enabled && !now.Enabled:
		ch.Enabled = new(true) // the update alone had turned it off
	}
	_, err = s.p.Workflows.Update(ctx, w.ID, ch)
	switch {
	case err != nil:
		return err
	case off || taken && w.Enabled:
		return errTurnedOff
	case taken:
		return errTakenOver
	}
	return nil
}

func (s *Service) liveDataSet(ctx context.Context, u *updating, st *step, part AppliedPart, l *live) error {
	dctx, err := as(ctx, identity.ScopeDatasetsWrite)
	if err != nil {
		return err
	}
	d, err := s.p.DataSets.Get(dctx, part.ID)
	if err != nil {
		return err
	}
	l.content = Content{Name: d.Name, Columns: d.Columns, Key: d.Key}
	l.wanted = func(next Content) Content {
		next.Key = d.Key
		added := slices.DeleteFunc(slices.Clone(next.Columns), func(c datasets.Column) bool {
			return slices.ContainsFunc(d.Columns, func(there datasets.Column) bool { return there.Name == c.Name })
		})
		next.Columns = slices.Concat(d.Columns, added)
		return next
	}
	l.show = func(want Content) {
		st.preview.DataSet = &DataSetPreview{Name: want.Name, Columns: want.Columns, Key: want.Key, Audience: d.Audience}
	}
	l.refuses = func(want Content) error {
		if !d.Manages {
			return datasets.ErrForbidden
		}
		return s.p.DataSets.Check(dctx, uuid.UUID{}, datasets.New{
			Name: want.Name, Columns: want.Columns, Key: want.Key, Audience: datasets.AudienceChannel,
		})
	}
	l.write = func(ctx context.Context, want Content) (rewritten, error) {
		wctx, err := as(ctx, identity.ScopeDatasetsWrite)
		if err != nil {
			return rewritten{}, err
		}
		next, err := s.p.DataSets.Update(wctx, d.ID, datasets.Change{Version: d.Version, Name: &want.Name, Columns: want.Columns})
		if err != nil {
			return rewritten{}, err
		}
		// The columns stay: rows may be in them by then.
		return rewritten{back: scoped(identity.ScopeDatasetsWrite, func(ctx context.Context) error {
			back, err := s.p.DataSets.Update(ctx, d.ID, datasets.Change{Version: next.Version, Name: &d.Name})
			if err == nil {
				was := part
				was.Hash = hashOf(Content{Name: back.Name, Columns: back.Columns, Key: back.Key})
				u.restored(was)
			}
			return err
		})}, nil
	}
	return nil
}

// liveDocument reads a new document; text put into a section of the
// channel's document is the channel's since, and is written once.
func (s *Service) liveDocument(ctx context.Context, u *updating, st *step, part AppliedPart, l *live) error {
	in, section := definition.DocumentOf(st.part.Fields)
	if section != "" {
		l.kept = true
		st.preview.Document = &DocumentPreview{Section: section, Markdown: in.Markdown}
		return nil
	}
	dctx, err := as(ctx, identity.ScopeDocumentsWrite)
	if err != nil {
		return err
	}
	var written time.Time
	if part.Written != nil {
		written = *part.Written
	}
	since, err := s.p.Documents.SinceWritten(dctx, part.ID, written)
	if err != nil {
		return err
	}
	since.Untouched = since.Untouched && part.Written != nil
	l.since, l.content = &since, Content{Title: since.Title, Markdown: since.Markdown}
	l.show = func(want Content) {
		st.preview.Document = &DocumentPreview{Title: want.Title, Markdown: want.Markdown, Writes: true}
	}
	l.refuses = func(want Content) error { return s.p.Documents.CheckRewrite(dctx, part.ID, want.Title, want.Markdown) }
	l.write = func(ctx context.Context, want Content) (rewritten, error) {
		wctx, err := as(ctx, identity.ScopeDocumentsWrite)
		if err != nil {
			return rewritten{}, err
		}
		// Writing it back is a change of its own, and so is a title put back
		// after the text was refused: the row notes when that was.
		restore := func(d documents.Document) {
			if !d.UpdatedAt.IsZero() {
				was := part
				was.Written = &d.UpdatedAt
				u.restored(was)
			}
		}
		d, err := s.p.Documents.Rewrite(wctx, part.ID, since.UpdatedAt, want.Title, want.Markdown)
		if err != nil {
			restore(d)
			if errors.Is(err, documents.ErrNotUndone) {
				return rewritten{back: func(context.Context) error { return err }}, err // for the answer to name it
			}
			return rewritten{}, err
		}
		return rewritten{written: &d.UpdatedAt, back: scoped(identity.ScopeDocumentsWrite, func(ctx context.Context) error {
			back, err := s.p.Documents.Rewrite(ctx, part.ID, d.UpdatedAt, since.Title, since.Markdown)
			if err == nil {
				restore(back)
			}
			return err
		})}, nil
	}
	return nil
}
