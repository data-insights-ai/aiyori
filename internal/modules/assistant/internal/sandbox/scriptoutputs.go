// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sandbox

import (
	"context"
	"path"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// outputPaths are where the run's result files are in its sandbox.
func outputPaths(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = path.Join(OutputDir, n)
	}
	return out
}

// sendOutputs gives the api each result file the script wrote, which it
// attaches to the answer, and returns their ids. The files are the
// sandbox's and so untrusted: only the paths it was asked for, each once
// (the sandbox left out any over its bound), and the api reads their type
// from the bytes; one the api refuses is left out.
func (s *ScriptRunner) sendOutputs(ctx context.Context, run SandboxRun, files []runs.SandboxFile) []uuid.UUID {
	if s.outputs == nil {
		return nil
	}
	var ids []uuid.UUID
	for _, name := range run.OutputNames {
		i := slices.IndexFunc(files, func(f runs.SandboxFile) bool { return f.Path == path.Join(OutputDir, name) })
		if i < 0 || len(ids) >= MaxRunFiles {
			continue
		}
		id, err := s.outputs.Output(ctx, run.ID, name, files[i].Content)
		if err == nil {
			ids = append(ids, id)
		}
	}
	return ids
}
