// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

// The rows of runs and their steps, and the values they hold.

import (
	"encoding/json/v2"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres/gen"
)

func toRuns(rows []gen.WorkflowsRun) ([]workflows.Run, error) {
	out := make([]workflows.Run, len(rows))
	for i, r := range rows {
		run, err := toRun(r)
		if err != nil {
			return nil, err
		}
		out[i] = run
	}
	return out, nil
}

func toRun(r gen.WorkflowsRun) (workflows.Run, error) {
	var data map[string]string
	if err := json.Unmarshal(r.Data, &data); err != nil {
		return workflows.Run{}, fmt.Errorf("a run's data: %w", err)
	}
	run := workflows.Run{
		ID: r.ID, WorkflowID: r.WorkflowID, Version: int(r.Version), ChannelID: r.ChannelID, State: workflows.RunState(r.State),
		Trigger: r.Trigger, TriggerKey: r.TriggerKey, StartedBy: orZero(r.StartedBy), Depth: int(r.Depth), Data: data,
		Position: r.Position, WaitUntil: orZeroTime(r.WaitUntil), Deadline: r.Deadline, Error: orEmpty(r.Error),
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, EndedAt: orZeroTime(r.EndedAt), PersonID: orZero(r.PersonID),
	}
	if run.PersonID != (uuid.UUID{}) {
		// Its person stands in channel_id (runChannel); it has no channel.
		run.ChannelID = uuid.UUID{}
	}
	return run, nil
}

func toStep(r gen.WorkflowsRunStep) workflows.StepRun {
	return workflows.StepRun{
		Path: r.Path, StepID: r.StepID, Kind: r.Kind, State: workflows.StepState(r.State), EffectID: r.EffectID,
		Error: orEmpty(r.Error), StartedAt: r.StartedAt, EndedAt: orZeroTime(r.EndedAt),
	}
}

func stepUpdate(runID uuid.UUID, st workflows.StepRun) gen.UpdateRunStepParams {
	return gen.UpdateRunStepParams{
		RunID: runID, Path: st.Path, State: string(st.State), EffectID: st.EffectID, Error: textPtr(st.Error),
		StartedAt: st.StartedAt, EndedAt: timePtr(st.EndedAt),
	}
}

func encodeData(data map[string]string) ([]byte, error) {
	if data == nil {
		data = map[string]string{}
	}
	return json.Marshal(data, json.Deterministic(true))
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func orZeroTime(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

func textPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func orEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// expired reports whether a run's data is empty, as retention leaves it
// (ExpireRunData); a run always starts with its trigger's values.
func expired(data []byte) bool {
	return len(data) == 0 || string(data) == "{}"
}

func nullable(id uuid.UUID) *uuid.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return &id
}

func orZero(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.UUID{}
	}
	return *id
}
