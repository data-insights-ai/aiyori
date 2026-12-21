// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sandbox

import (
	"context"
	"io"
	"path"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// InputRuns tell whose a running run's input is: who asked for it, with
// which API key and in which channel, if file is one of its inputs;
// ErrNotFound otherwise. internal/modules/assistant/internal/postgres
// implements it for the api.
type InputRuns interface {
	InputOf(ctx context.Context, runID, file uuid.UUID) (RunAsker, error)
}

// RunAsker is who asked for a run, with the API key they asked with (zero
// for a browser session), and in which channel.
type RunAsker struct {
	RequestedBy uuid.UUID
	KeyID       uuid.UUID
	ChannelID   uuid.UUID
}

// Principals give the principal of a person, as their session would
// have it; the identity service answers it.
type Principals interface {
	PrincipalOf(ctx context.Context, userID, keyID uuid.UUID) (identity.Principal, error)
}

// Files open a file for the caller in ctx; the chat service answers it.
type Files interface {
	Download(ctx context.Context, id uuid.UUID) (chat.Attachment, io.ReadCloser, error)
}

// ScriptInputs serves the api's internal route that gives the work role
// a running script's input file (docs/explanation/agent-tools.md): the work role holds no
// storage key, and the file is read with the rights of the person who
// asked, as they have them now.
type ScriptInputs struct {
	runs   InputRuns
	people Principals
	files  Files
}

// NewScriptInputs returns the service of input files.
func NewScriptInputs(runs InputRuns, people Principals, files Files) *ScriptInputs {
	return &ScriptInputs{runs: runs, people: people, files: files}
}

// Open opens file for the running run runID: only an input of that run,
// only while it runs, only a file of its channel that the person who
// asked still reads, with the API key they asked with when they did
// (ADR 0009). Anything else is ErrNotFound. The caller closes
// the reader.
func (s *ScriptInputs) Open(ctx context.Context, runID, file uuid.UUID) (chat.Attachment, io.ReadCloser, error) {
	run, err := s.runs.InputOf(ctx, runID, file)
	if err != nil {
		return chat.Attachment{}, nil, err
	}
	p, err := s.people.PrincipalOf(ctx, run.RequestedBy, run.KeyID)
	if err == nil {
		p, err = p.Doing(identity.ScopeChatRead)
	}
	if err != nil {
		return chat.Attachment{}, nil, assistant.ErrNotFound
	}
	att, body, err := s.files.Download(identity.WithPrincipal(ctx, p), file)
	if err != nil {
		return chat.Attachment{}, nil, assistant.ErrNotFound
	}
	if att.ChannelID != run.ChannelID || att.Size > MaxInputBytes {
		_ = body.Close()
		return chat.Attachment{}, nil, assistant.ErrNotFound
	}
	return att, body, nil
}

// InputFetcher gets a running run's input file from the api, which
// checks it (ScriptInputs); internal/app implements it over mutual TLS.
type InputFetcher interface {
	Input(ctx context.Context, runID, file uuid.UUID) (runs.SandboxFile, error)
}

// fetch gets the run's input files, within MaxInputBytes together.
func (s *ScriptRunner) fetch(ctx context.Context, run SandboxRun) ([]runs.SandboxFile, error) {
	if len(run.Inputs) == 0 {
		return nil, nil
	}
	if s.inputs == nil {
		return nil, ErrInputs
	}
	out := make([]runs.SandboxFile, 0, len(run.Inputs))
	size := 0
	for _, id := range run.Inputs {
		f, err := s.inputs.Input(ctx, run.ID, id)
		if err != nil {
			return nil, err
		}
		if size += len(f.Content); size > MaxInputBytes {
			return nil, ErrInputs
		}
		// A name is a file in /workspace/input, never a path; one that is
		// none or taken goes by the file's id.
		f.Path = path.Base(strings.ReplaceAll(f.Path, `\`, "/"))
		if f.Path == "." || f.Path == ".." || f.Path == "/" || slices.ContainsFunc(out, func(o runs.SandboxFile) bool { return o.Path == f.Path }) {
			f.Path = id.String() + "-" + strings.TrimLeft(f.Path, "./")
		}
		f.Script = false
		out = append(out, f)
	}
	return out, nil
}

// joinIDs lists input files by id for the audit log, never by name.
func joinIDs(ids []uuid.UUID) string {
	s := make([]string, len(ids))
	for i, id := range ids {
		s[i] = id.String()
	}
	return strings.Join(s, ",")
}
