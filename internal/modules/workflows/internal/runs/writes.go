// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

// The steps that write what stays beside the messages: a document, and a
// data set's rows.

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/filling"
)

// documentTries is how often a section is read again when someone changed
// it meanwhile; then the step fails.
const documentTries = 3

// wroteDocument is what a document step wrote: the document, and whether
// that is in effect.
type wroteDocument struct {
	documents.Document
	inEffect bool
	editID   uuid.UUID
}

// document creates a document or changes one as the workflow's account, for
// whom the workflow acts, who must be able to post there: in effect, or
// as a suggestion a person accepts, by the workflow's and the channel's
// autonomy and by what the run read (docs/explanation/workflows.md,
// "Autonomy"). The edit's id is the step's effect id, so a job that runs
// twice writes once.
func (s *Service) document(ctx context.Context, a act) (outcome, error) {
	if s.p.Documents == nil {
		return outcome{failed: workflows.ErrorUnavailable}, nil
	}
	place, target, failed, err := s.documentPlace(a)
	if err != nil || failed != nil {
		return deref(failed), err
	}
	// Who may post in a place, not only reply there, writes its documents;
	// the text is no message.
	msg, failed, err := s.ownerMayPost(a, place, chat.NewMessage{Markdown: a.step.Kind})
	if failed != nil && failed.lost {
		s.leave(ctx, a.w.AccountID, place)
	}
	if err != nil || failed != nil {
		return deref(failed), err
	}
	as, failed, err := s.poster(ctx, a, place, &msg)
	if err != nil || failed != nil {
		return deref(failed), err
	}
	run, err := s.documentRun(a, msg)
	if err != nil {
		return outcome{}, err
	}
	d, err := s.writeDocument(as, a, place, target, run)
	if documentRefused(err) {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	if err != nil {
		return outcome{}, err
	}
	key := "steps." + a.step.ID + "."
	effect := map[string]string{"documentId": d.ID.String(), "messageId": d.MessageID.String(), "inEffect": strconv.FormatBool(d.inEffect)}
	if d.editID != (uuid.UUID{}) {
		effect["editId"] = d.editID.String()
	}
	return outcome{values: map[string]string{
		key + "document": d.ID.String(), key + "message": d.MessageID.String(), key + "inEffect": strconv.FormatBool(d.inEffect),
	}, acted: acted(a, place, effect)}, nil
}

// documentPlace is where the step writes: the place of the document it
// names, one the trigger or an earlier step gave, or the step's place,
// whose channel document it changes (target zero).
func (s *Service) documentPlace(a act) (place, target uuid.UUID, failed *outcome, err error) {
	stepFailed := &outcome{failed: workflows.ErrorStepFailed}
	if _, named := a.step.Fields["document"]; !named {
		if place, err = s.place(a); err != nil {
			return place, target, stepFailed, nil //nolint:nilerr // a place the engine cannot read fails the step
		}
		return place, target, nil, nil
	}
	if target, err = targetOf(a, "document"); err != nil {
		return place, target, stepFailed, nil //nolint:nilerr // a run without the document has nothing to change
	}
	d, err := s.p.Documents.Document(a.owner, target)
	if documentRefused(err) {
		return place, target, stepFailed, nil
	}
	return d.ChannelID, target, nil, err
}

// documentRun is the run as the documents judge what it writes, and
// as msg, which its poster posts, names it.
func (s *Service) documentRun(a act, msg chat.NewMessage) (documents.Run, error) {
	material, err := s.runMaterial(a, "title", "heading", "text")
	return documents.Run{
		ID: a.r.ID, For: actorID(a.w), Owner: a.w.OwnerID, OfAdmins: a.w.Workspace(), Propose: a.w.Autonomy == identity.AutonomyPropose, Material: material,
		Cause: documents.Cause{WorkflowID: a.w.ID, RunDepth: a.r.Depth}, Automation: msg.Automation, PostedBy: msg.Run,
	}, err
}

// writeDocument makes the step's change as the workflow's account.
func (s *Service) writeDocument(as context.Context, a act, place, target uuid.UUID, run documents.Run) (wroteDocument, error) {
	text, err := s.fill(a, "text")
	if err != nil {
		return wroteDocument{}, err
	}
	write, _ := a.step.Fields["write"].(string)
	if write == "create" {
		title, err := s.line(a, "title")
		if err != nil {
			return wroteDocument{}, err
		}
		in := documents.NewDocument{ID: a.claim.EffectID, ChannelID: place, Title: title, Markdown: text, Run: run}
		d, wrote, err := s.p.Documents.CreateDocument(as, in)
		return wroteDocument{d.Document, wrote.InEffect, wrote.EditID}, err
	}
	var d documents.Document
	if target == (uuid.UUID{}) {
		d, err = s.p.Documents.OpenChannelDocumentIn(as, place, run)
	} else {
		d, err = s.p.Documents.Document(as, target)
	}
	if err != nil {
		return wroteDocument{}, err
	}
	in := documents.NewEdit{DocumentID: d.ID, Ref: a.claim.EffectID, Run: run, Edits: []documents.BlockEdit{{Op: documents.OpAppend, Markdown: text}}}
	var wrote documents.Edited
	if write == "section" {
		wrote, err = s.writeSection(as, a, in, text)
	} else {
		wrote, err = s.p.Documents.Edit(as, in)
	}
	return wroteDocument{d, wrote.InEffect, wrote.EditID}, err
}

// writeSection puts text under the step's heading, reading the document
// again while others change it.
func (s *Service) writeSection(as context.Context, a act, in documents.NewEdit, text string) (documents.Edited, error) {
	heading, err := s.line(a, "heading")
	if err != nil {
		return documents.Edited{}, err
	}
	if heading == "" {
		return documents.Edited{}, fmt.Errorf("%w: the heading is empty", documents.ErrInvalidInput)
	}
	for try := 1; ; try++ {
		blocks, err := s.p.Documents.Blocks(as, in.DocumentID)
		if err != nil {
			return documents.Edited{}, err
		}
		in.Edits = sectionEdits(blocks, heading, text)
		wrote, err := s.p.Documents.Edit(as, in)
		if !errors.Is(err, documents.ErrChanged) || try == documentTries {
			return wrote, err
		}
	}
}

// line is a field's text with its values as they are, on one line that is
// no Markdown.
func (s *Service) line(a act, field string) (string, error) {
	text, _ := a.step.Fields[field].(string)
	filled, err := engine.Fill(text, s.resolver(a))
	return strings.Join(strings.Fields(filled), " "), err
}

// sectionEdits put text under the first heading that reads as heading, in
// place of the blocks there up to the next heading of its level or a
// higher one; a document without it gets both at its end.
func sectionEdits(blocks []documents.Block, heading, text string) []documents.BlockEdit {
	at, level := -1, 0
	for i, b := range blocks {
		if n, words := headingOf(b); n > 0 && (strings.EqualFold(words, heading) || strings.EqualFold(unescaped(words), heading)) {
			at, level = i, n
			break
		}
	}
	if at < 0 {
		return []documents.BlockEdit{{Op: documents.OpAppend, Markdown: "## " + escaped(heading) + "\n\n" + text}}
	}
	var out []documents.BlockEdit
	for _, b := range blocks[at+1:] {
		if n, _ := headingOf(b); n > 0 && n <= level {
			break
		}
		out = append(out, documents.BlockEdit{Op: documents.OpReplace, Block: b.Name})
	}
	if len(out) == 0 {
		return []documents.BlockEdit{{Op: documents.OpInsertAfter, Block: blocks[at].Name, Markdown: text}}
	}
	out[0].Markdown = text
	return out
}

// punctuation is what Markdown may read as more than text.
var punctuation = regexp.MustCompile("[!-/:-@\\[-`{-~]")

// escaped is text as Markdown that reads as it stands: a value in it
// mentions nobody, and links, formats and starts nothing.
func escaped(text string) string { return punctuation.ReplaceAllString(text, `\$0`) }

var escapes = regexp.MustCompile("\\\\([!-/:-@\\[-`{-~])")

// unescaped is the text that a heading's Markdown escapes.
func unescaped(markdown string) string { return escapes.ReplaceAllString(markdown, "$1") }

// headingOf is a block's level and words when it is a heading, else 0.
func headingOf(b documents.Block) (level int, words string) {
	line := strings.TrimSpace(b.Markdown)
	rest := strings.TrimLeft(line, "#")
	level = len(line) - len(rest)
	if b.Type != "heading" || level == 0 {
		return 0, ""
	}
	return level, strings.Join(strings.Fields(rest), " ")
}

// documentRefused reports whether the documents refused the step, which
// fails it; any other error may pass, and River retries.
func documentRefused(err error) bool {
	for _, e := range []error{
		documents.ErrNotFound, documents.ErrForbidden, documents.ErrInvalidInput, documents.ErrConflict, documents.ErrChanged,
	} {
		if errors.Is(err, e) {
			return true
		}
	}
	return Refused(err)
}

// keptDocument is the channel document an upkeep's assistant agent keeps,
// created as the assistant when the channel has none; zero where it may
// not. It creates none where the channel lets automation only propose, as
// a new document is no proposal, nor for an owner who may not post in the
// channel now, not only reply there: as for the document step.
func (s *Service) keptDocument(ctx context.Context, a act, agent uuid.UUID) (uuid.UUID, error) {
	if s.p.Documents == nil {
		return uuid.UUID{}, nil
	}
	place := a.r.ChannelID
	p, err := s.p.Accounts.PrincipalOf(ctx, agent, uuid.UUID{})
	if err != nil {
		return uuid.UUID{}, err
	}
	p.Channels = []uuid.UUID{place}
	ctx = identity.WithPrincipal(ctx, p)
	autonomy, err := s.p.Chat.Autonomy(ctx, place)
	if err != nil {
		return uuid.UUID{}, err
	}
	_, refused, err := s.ownerMayPost(a, place, chat.NewMessage{Markdown: a.step.Kind})
	if err != nil {
		return uuid.UUID{}, err
	}
	var d documents.Document
	if autonomy == identity.AutonomyAct && refused == nil {
		d, err = s.p.Documents.OpenChannelDocumentIn(ctx, place, documents.Run{
			ID: a.r.ID, For: actorID(a.w), Owner: a.w.OwnerID, OfAdmins: a.w.Workspace(),
			Cause: documents.Cause{WorkflowID: a.w.ID, RunDepth: a.r.Depth},
		})
	} else {
		d, err = s.p.Documents.ChannelDocument(ctx, place)
	}
	if documentRefused(err) {
		return uuid.UUID{}, nil
	}
	return d.ID, err
}

// decisionRecheck is how long a first write that waits for a person looks
// again by itself, should the wake of their decision be lost.
const decisionRecheck = time.Hour

// dataSet writes the step's rows into its data set, with the rights of
// the workflow's owner now. The step's effect id is the first row's, so a
// job that runs twice writes once.
func (s *Service) dataSet(ctx context.Context, a act) (outcome, error) {
	if s.p.DataSets == nil {
		return outcome{failed: workflows.ErrorUnavailable}, nil
	}
	id, err := targetOf(a, "dataSet")
	if err != nil {
		return outcome{failed: workflows.ErrorStepFailed}, nil //nolint:nilerr // a data set the engine cannot read fails the step
	}
	rows, ok, err := filling.Rows(a.step.Fields, s.resolver(a))
	if err != nil {
		return outcome{}, err
	}
	if !ok {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	written := func(n int) outcome {
		return outcome{
			values: map[string]string{"steps." + a.step.ID + ".rows": strconv.Itoa(n)},
			acted:  acted(a, a.r.ChannelID, map[string]string{"dataSetId": id.String(), "rows": strconv.Itoa(n)}),
		}
	}
	if len(rows) == 0 {
		return written(0), nil
	}
	out, err := s.p.DataSets.Fill(a.owner, datasets.Fill{
		DataSetID: id, WorkflowID: a.w.ID, EffectID: a.claim.EffectID, Rows: rows, Propose: a.w.Autonomy == identity.AutonomyPropose,
	})
	switch {
	case Refused(err) || filling.Refused(err):
		return outcome{failed: workflows.ErrorStepFailed}, nil
	case err != nil:
		return outcome{}, err
	case out.Waits:
		return outcome{waitUntil: a.now.Add(decisionRecheck)}, nil
	}
	return written(out.Rows), nil
}
