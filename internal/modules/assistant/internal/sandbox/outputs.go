// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sandbox

import (
	"bytes"
	"context"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// MaxOutputBytes bounds one file a sandbox run gives its answer.
const MaxOutputBytes = 8 << 20

// OutputClaim is the run a file was counted for: its kind, the answer it
// goes to and the assistant it is stored as.
type OutputClaim struct {
	Kind        SandboxKind
	ReplyID     uuid.UUID
	AssistantID uuid.UUID
}

// OutputFile is what a run's file is judged by before it is counted: its
// name and whether its bytes are a JPEG.
type OutputFile struct {
	Name string
	JPEG bool
}

// Fits reports whether a run of kind whose call named names may give f:
// a browser run JPEG screenshots only, a script run only the result
// files its call named. The postgres claim holds the same rule.
func (f OutputFile) Fits(kind SandboxKind, names []string) bool {
	if kind == SandboxBrowser {
		return f.JPEG
	}
	return slices.Contains(names, f.Name)
}

// OutputRuns count a file of a running sandbox run that may give it
// (OutputFile.Fits), at most maxFiles a run, and tell which answer it
// goes to and as which assistant; ErrNotFound for any other run, one
// past its files or a file it may not give, which is not counted.
// internal/modules/assistant/internal/postgres implements it for the api.
type OutputRuns interface {
	ClaimOutput(ctx context.Context, runID uuid.UUID, file OutputFile, maxFiles int) (OutputClaim, error)
}

// AnswerFiles attach a file to the caller's open answer; the chat service
// answers it.
type AnswerFiles interface {
	AttachToAnswer(ctx context.Context, replyID uuid.UUID, in chat.Upload) (chat.Attachment, error)
}

// RunOutputs serves the api's internal route that takes a running sandbox
// run's file from the work role (docs/explanation/agent-tools.md): a browser's screenshot or a
// script's result. The work role holds no storage key, and the file is
// stored as the run's assistant, with its rights as it has them now, on
// the answer the run belongs to, so the result arrives in the thread.
type RunOutputs struct {
	runs    OutputRuns
	people  Principals
	answers AnswerFiles
}

// NewRunOutputs returns the service of sandbox runs' files.
func NewRunOutputs(runs OutputRuns, people Principals, answers AnswerFiles) *RunOutputs {
	return &RunOutputs{runs: runs, people: people, answers: answers}
}

// jpegMagic starts every JPEG file.
var jpegMagic = []byte{0xff, 0xd8, 0xff}

// Attach stores a file of the running run runID and attaches it to the
// run's answer, returning its id: at most assistant.MaxRunFiles a run, of a browser
// run JPEG only, of a script run only the names its call asked for.
// contentType is what the api read from the bytes (http.DetectContentType),
// never what the sandbox says; a browser run's is image/jpeg. Another run,
// a file it may not give, a disabled assistant or an answer that closed is
// ErrNotFound; the chat service's limits and errors hold.
func (b *RunOutputs) Attach(ctx context.Context, runID uuid.UUID, name, contentType string, content []byte) (uuid.UUID, error) {
	if len(content) > MaxOutputBytes {
		return uuid.UUID{}, assistant.ErrInvalidInput
	}
	file := OutputFile{Name: name, JPEG: bytes.HasPrefix(content, jpegMagic)}
	claim, err := b.runs.ClaimOutput(ctx, runID, file, MaxRunFiles)
	if err != nil {
		return uuid.UUID{}, err
	}
	if claim.Kind == SandboxBrowser {
		contentType = "image/jpeg"
	}
	p, err := b.people.PrincipalOf(ctx, claim.AssistantID, uuid.UUID{})
	if err != nil {
		return uuid.UUID{}, assistant.ErrNotFound
	}
	att, err := b.answers.AttachToAnswer(identity.WithPrincipal(ctx, p), claim.ReplyID, chat.Upload{
		Name: name, ContentType: contentType, Body: bytes.NewReader(content),
	})
	if err != nil {
		return uuid.UUID{}, err
	}
	return att.ID, nil
}
