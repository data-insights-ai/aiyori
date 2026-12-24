// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
)

// toDataSet is a data set as its caller may see it. Outside its readers
// that is its id and what the caller manages: never its name, its columns
// or when something was written.
func toDataSet(v datasets.View) api.DataSet {
	out := api.DataSet{
		Id: types.UUID(v.ID), ChannelId: types.UUID(v.ChannelID), State: api.DataSetState(v.State), Version: v.Version, CanManage: v.Manages,
	}
	restricted := v.State == datasets.StateRestricted
	if !restricted || v.Manages {
		out.Audience = new(api.DataSetAudience(v.Audience))
		if v.Audience == datasets.AudienceChosen {
			out.Readers = &api.DataSetReaders{People: toIDs(v.People), Groups: toIDs(v.Groups)}
		}
	}
	if restricted {
		return out
	}
	columns := make([]api.DataSetColumn, len(v.Columns))
	for i, c := range v.Columns {
		columns[i] = api.DataSetColumn{Name: c.Name, Type: api.DataSetColumnType(c.Type)}
	}
	fillers := make([]api.DataSetFiller, len(v.Fillers))
	for i, f := range v.Fillers {
		fillers[i] = api.DataSetFiller{
			WorkflowId: types.UUID(f.WorkflowID), Attached: f.AgreedBy != uuid.UUID{}, OwnerId: optionalID(f.Owner), Name: optionalText(f.Name),
		}
	}
	out.Name, out.Columns, out.KeyColumn, out.RowCount, out.Workflows = &v.Name, &columns, optionalText(v.Key), &v.Rows, &fillers
	out.WrittenAt, out.CreatedBy, out.CreatedAt, out.UpdatedAt = optionalTime(v.WrittenAt), optionalID(v.CreatedBy), &v.CreatedAt, &v.UpdatedAt
	if v.Failure.Reason != "" {
		out.Failure = &api.DataSetFailure{At: v.Failure.At, Reason: api.DataSetFailureReason(v.Failure.Reason)}
	}
	if v.Source != nil {
		out.Source = &api.DataSetSource{Tool: v.Source.Tool, Arguments: v.Source.Arguments, RowsField: optionalText(v.Source.Rows)}
	}
	return out
}

// personal is a data set in its creator's export, as they may see it now,
// with when they created it. Its rows and workflows are not theirs.
func personal(v datasets.View) api.DataSet {
	out := toDataSet(v)
	out.CreatedAt, out.RowCount, out.Workflows = &v.CreatedAt, nil, nil
	return out
}

func toRow(r datasets.Row) api.DataSetRow {
	return api.DataSetRow{
		Id: types.UUID(r.ID), Cells: api.DataSetCells(r.Cells), WrittenAt: r.WrittenAt, WrittenBy: optionalID(r.By), WorkflowId: optionalID(r.WorkflowID),
	}
}

func (h *Handlers) toPolicy(p datasets.Policy) api.DataSetPolicy {
	return api.DataSetPolicy{
		Version: p.Version, Limits: toLimits(p.Limits), Ceilings: toLimits(h.service.Ceilings()), Tools: p.Tools,
		UpdatedBy: optionalID(p.UpdatedBy), UpdatedAt: optionalTime(p.UpdatedAt),
	}
}

func toLimits(l datasets.Limits) api.DataSetLimits {
	return api.DataSetLimits{PerChannel: l.PerChannel, Rows: l.Rows, WritesPerMinute: l.WritesPerMinute}
}

func columnsOf(in []api.DataSetColumn) []datasets.Column {
	out := make([]datasets.Column, len(in))
	for i, c := range in {
		out[i] = datasets.Column{Name: c.Name, Type: datasets.Type(c.Type)}
	}
	return out
}

func readersOf(in *api.DataSetReaders) (people, groups []uuid.UUID) {
	if in == nil {
		return nil, nil
	}
	return fromIDs(in.People), fromIDs(in.Groups)
}

func sourceOf(in *api.DataSetSource) *datasets.Source {
	if in == nil {
		return nil
	}
	out := &datasets.Source{Tool: in.Tool, Arguments: in.Arguments}
	if in.RowsField != nil {
		out.Rows = *in.RowsField
	}
	return out
}

func toIDs(ids []uuid.UUID) []types.UUID {
	out := make([]types.UUID, len(ids))
	for i, id := range ids {
		out[i] = types.UUID(id)
	}
	return out
}

func fromIDs(ids []types.UUID) []uuid.UUID {
	out := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		out[i] = uuid.UUID(id)
	}
	return out
}

func optionalID(id uuid.UUID) *types.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return new(types.UUID(id))
}

func optionalText(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func optionalTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
