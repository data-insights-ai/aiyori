// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying

// The data set and the document parts (docs/explanation/templates.md,
// "Applying"): their previews, their operations as the caller, and what
// removing does to them. Both hold what people work with, so removing
// takes back only what nobody has touched.

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
)

// DataSets are the datasets module's operations a data set part runs
// (createDataSet, updateDataSet, deleteDataSet).
type DataSets interface {
	Check(ctx context.Context, channelID uuid.UUID, in datasets.New) error
	Create(ctx context.Context, channelID uuid.UUID, in datasets.New) (datasets.View, error)
	Get(ctx context.Context, id uuid.UUID) (datasets.View, error)
	Update(ctx context.Context, id uuid.UUID, ch datasets.Change) (datasets.View, error)
	Delete(ctx context.Context, id uuid.UUID) error
	DeleteUnused(ctx context.Context, id uuid.UUID) (bool, error)
}

// Documents are the documents module's operations a document part runs:
// a new document (createDocument), or text for an empty section of the
// channel's document. Removing deletes only what nobody touched.
type Documents interface {
	CheckDocument(ctx context.Context, in documents.NewDocument) error
	CreateDocument(ctx context.Context, in documents.NewDocument) (documents.Text, documents.Edited, error)
	SinceWritten(ctx context.Context, id uuid.UUID, written time.Time) (documents.Since, error)
	CheckRewrite(ctx context.Context, id uuid.UUID, title, markdown string) error
	Rewrite(ctx context.Context, id uuid.UUID, written time.Time, title, markdown string) (documents.Document, error)
	Delete(ctx context.Context, id uuid.UUID) error
	DeleteUntouched(ctx context.Context, id uuid.UUID, written time.Time) (bool, error)
	CheckSection(ctx context.Context, channelID uuid.UUID, section documents.Section, markdown string) (bool, error)
	FillSection(ctx context.Context, channelID uuid.UUID, section documents.Section, markdown string) (documents.Filled, error)
	Edit(ctx context.Context, in documents.NewEdit) (documents.Edited, error)
}

// DataSetPreview is the data set applying creates, empty.
type DataSetPreview struct {
	Name    string
	Columns []datasets.Column
	Key     string
	// Audience is who reads its rows.
	Audience datasets.Audience
}

// DocumentPreview is what applying writes: a new document, or Section of
// the channel's document.
type DocumentPreview struct {
	Title    string
	Section  documents.Section
	Markdown string
	// Writes is false for a section that has text already, or that nobody
	// kept: applying leaves it.
	Writes bool
}

// placed is the channel of a data set or a document part: an existing
// one's id, or zero for one applying creates, which the preview names.
func placed(pl *plan, st *step) (uuid.UUID, error) {
	if at, ok := pl.newPlace(st.part.Index); ok {
		st.preview.ChannelPart = &at
		return uuid.UUID{}, nil
	}
	var err error
	st.preview.ChannelID, err = channelOf(st.part)
	return st.preview.ChannelID, err
}

func (s *Service) checkDataSet(ctx context.Context, pl *plan, st *step) (error, error) {
	in := definition.DataSetOf(st.part.Fields)
	st.preview.DataSet = &DataSetPreview{Name: in.Name, Columns: in.Columns, Key: in.Key, Audience: in.Audience}
	channel, err := placed(pl, st)
	if err != nil {
		return nil, err
	}
	dctx, refused := as(ctx, identity.ScopeDatasetsWrite)
	if refused != nil {
		return refused, nil
	}
	return s.p.DataSets.Check(dctx, channel, in), nil
}

func (s *Service) checkDocument(ctx context.Context, pl *plan, st *step) (error, error) {
	in, section := definition.DocumentOf(st.part.Fields)
	st.preview.Document = &DocumentPreview{Title: in.Title, Section: section, Markdown: in.Markdown, Writes: true}
	if section != "" {
		st.preview.Document.Title = ""
	}
	var err error
	if in.ChannelID, err = placed(pl, st); err != nil {
		return nil, err
	}
	dctx, refused := as(ctx, identity.ScopeDocumentsWrite)
	if refused != nil {
		return refused, nil
	}
	if section == "" || in.ChannelID == (uuid.UUID{}) {
		return s.p.Documents.CheckDocument(dctx, in), nil
	}
	writes, refused := s.p.Documents.CheckSection(dctx, in.ChannelID, section, in.Markdown)
	st.preview.Document.Writes = writes
	return refused, nil
}

// createDataSet creates the data set, empty, in the part's channel.
func (s *Service) createDataSet(ctx context.Context, st step, part AppliedPart) (AppliedPart, func(context.Context) error, error) {
	dctx, err := as(ctx, identity.ScopeDatasetsWrite)
	if err != nil {
		return part, nil, err
	}
	d, err := s.p.DataSets.Create(dctx, st.preview.ChannelID, definition.DataSetOf(st.part.Fields))
	if err != nil {
		return part, nil, err
	}
	part.ID, part.Created = d.ID, true
	return part, scoped(identity.ScopeDatasetsWrite, func(ctx context.Context) error { return s.p.DataSets.Delete(ctx, d.ID) }), nil
}

// createDocument creates the document, or fills the section of the
// channel's.
func (s *Service) createDocument(ctx context.Context, st step, part AppliedPart) (AppliedPart, func(context.Context) error, error) {
	dctx, err := as(ctx, identity.ScopeDocumentsWrite)
	if err != nil {
		return part, nil, err
	}
	in, section := definition.DocumentOf(st.part.Fields)
	in.ChannelID = st.preview.ChannelID
	if section != "" {
		return s.fillSection(dctx, in, section, part)
	}
	in.ID = uuid.NewV7()
	back := scoped(identity.ScopeDocumentsWrite, func(ctx context.Context) error { return s.p.Documents.Delete(ctx, in.ID) })
	d, _, err := s.p.Documents.CreateDocument(dctx, in)
	if err != nil {
		// It may be there without its text.
		if undo := back(context.WithoutCancel(ctx)); !errors.Is(undo, documents.ErrNotFound) {
			err = errors.Join(err, undo)
		}
		return part, nil, err
	}
	part.ID, part.Created, part.Written = d.ID, true, &d.UpdatedAt
	return part, back, nil
}

// fillSection writes the part's text into the channel's document. That
// document is the channel's, not the template's: removing leaves it, and
// only a failed applying takes the text out again.
func (s *Service) fillSection(
	ctx context.Context, in documents.NewDocument, section documents.Section, part AppliedPart,
) (AppliedPart, func(context.Context) error, error) {
	// What it wrote before it failed is taken out too.
	wrote, err := s.p.Documents.FillSection(ctx, in.ChannelID, section, in.Markdown)
	part.ID = wrote.Document.ID
	if len(wrote.Blocks) == 0 {
		return part, nil, err
	}
	return part, scoped(identity.ScopeDocumentsWrite, func(ctx context.Context) error {
		out := documents.NewEdit{DocumentID: part.ID, Ref: uuid.NewV7()}
		for _, block := range wrote.Blocks {
			out.Edits = append(out.Edits, documents.BlockEdit{Op: documents.OpReplace, Block: block})
		}
		_, err := s.p.Documents.Edit(ctx, out)
		return err
	}), err
}

// removeContent removes a data set or a document applying created unless
// someone has used it since: a data set with rows and a document people
// changed or replied to stay. kept says a document of the applied
// template stayed: then so does the data set it may show.
func (s *Service) removeContent(ctx context.Context, part AppliedPart, kept bool) (Outcome, error) {
	if part.Kind == definition.KindDocument {
		if part.Written == nil {
			return Kept, nil
		}
		dctx, err := as(ctx, identity.ScopeDocumentsWrite)
		if err != nil {
			return "", err
		}
		deleted, err := s.p.Documents.DeleteUntouched(dctx, part.ID, *part.Written)
		if errors.Is(err, documents.ErrKept) { // a legal hold covers it
			return Kept, nil
		}
		return outcomeOf(deleted, err)
	}
	if kept {
		return Kept, nil
	}
	dctx, err := as(ctx, identity.ScopeDatasetsWrite)
	if err != nil {
		return "", err
	}
	return outcomeOf(s.p.DataSets.DeleteUnused(dctx, part.ID))
}

// outcomeOf is what became of a part by whether it was deleted: one not
// found is gone.
func outcomeOf(deleted bool, err error) (Outcome, error) {
	if err != nil {
		if refusal, _ := refusalOf(err); refusal != nil && refusal.Code == RefusedNotFound {
			return Gone, nil
		}
		return "", fmt.Errorf("remove: %w", err)
	}
	if deleted {
		return Removed, nil
	}
	return Kept, nil
}
