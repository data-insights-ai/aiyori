// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
)

// Personal is the module's part of a person's data: the data sets they
// created and the rows written with their rights. Erasing drops their name
// and keeps the rows, as for a channel's messages; nothing of the module
// writes as them (StageData). The retention sweep removes a channel's old
// rows, what holds no longer keep and the names people asks for.
func Personal(s *datasets.Service, people identity.Erasures) module.Personal {
	return module.Personal{
		Stage: module.StageData,
		Erase: func(ctx context.Context, e module.Erasure) error { return s.ErasePerson(ctx, e.Person) },
		Export: func(ctx context.Context, me uuid.UUID) (func(module.ExportWriter), error) {
			created, err := s.CreatedBy(ctx, me)
			if err != nil {
				return nil, err
			}
			return func(w module.ExportWriter) {
				w.Items("dataSets", module.All(created, personal))
				w.Items("dataSetRows", module.Each(s.RowsBy(ctx, me), toRow))
			}, nil
		},
		Retain: func(ctx context.Context, r module.Retention) (module.Removed, error) {
			out := module.Removed{}
			var errs []error
			for _, e := range r.Expiries {
				n, err := s.Expire(ctx, e.Before, e.Channel)
				out["dataSetRows"] += n
				errs = append(errs, err)
			}
			errs = append(errs, s.ForgetErased(ctx, people), s.ReleaseKept(ctx))
			return out, errors.Join(errs...)
		},
	}
}

// Held is the module's part of a legal hold's export (module.Held): the
// rows it covers, whoever may read the data sets.
type Held struct {
	s      *datasets.Service
	scopes datasets.ScopeOf
}

// NewHeld answers through s with what scopes says a hold covers.
func NewHeld(s *datasets.Service, scopes datasets.ScopeOf) Held { return Held{s, scopes} }

var _ module.Held = Held{}

// HeldRow is a row in a hold's export, or a write that waits for a person
// with all its rows.
type HeldRow struct {
	ID         uuid.UUID      `json:"id"`
	DataSetID  uuid.UUID      `json:"dataSetId"`
	DataSet    string         `json:"dataSet"`
	Cells      datasets.Cells `json:"cells,omitzero"`
	WrittenBy  uuid.UUID      `json:"writtenBy,omitzero"`
	WorkflowID uuid.UUID      `json:"workflowId,omitzero"`
	WrittenAt  time.Time      `json:"writtenAt"`
	// RemovedAt is when it was replaced or removed; absent while it is there.
	RemovedAt time.Time `json:"removedAt,omitzero"`
	// Waiting are the rows of a write that waits, which has no Cells.
	Waiting []datasets.Cells `json:"waiting,omitempty"`
}

// HeldFile implements module.Held.
func (Held) HeldFile() string { return "data-sets.jsonl" }

// HeldConversations implements module.Held.
func (h Held) HeldConversations(ctx context.Context, hold chat.Hold) ([]uuid.UUID, error) {
	scope, err := h.scopes.ScopeOf(ctx, hold)
	if err != nil {
		return nil, err
	}
	return h.s.HeldChannels(ctx, scope)
}

// HeldItems implements module.Held: in the order the rows were written, a
// row's id its place, a write's that waits its effect id.
func (h Held) HeldItems(ctx context.Context, hold chat.Hold, channelID uuid.UUID, after string) iter.Seq2[module.HeldItem, error] {
	return func(yield func(module.HeldItem, error) bool) {
		if err := h.items(ctx, hold, channelID, after, func(i module.HeldItem) bool { return yield(i, nil) }); err != nil {
			yield(module.HeldItem{}, err)
		}
	}
}

func (h Held) items(ctx context.Context, hold chat.Hold, channelID uuid.UUID, after string, yield func(module.HeldItem) bool) error {
	var from uuid.UUID
	if after != "" {
		var err error
		if from, err = uuid.Parse(after); err != nil {
			return fmt.Errorf("datasets: cursor %q: %w", after, err)
		}
	}
	scope, err := h.scopes.ScopeOf(ctx, hold)
	if err != nil {
		return err
	}
	for more := true; more; {
		page, err := h.s.HeldRows(ctx, hold, scope, channelID, from)
		if err != nil {
			return err
		}
		more = len(page) == datasets.HeldPage
		for _, r := range page {
			from = r.ID
			item, err := h.item(ctx, r)
			if errors.Is(err, datasets.ErrNotFound) {
				// Decided or taken back since: its copies come right
				// behind it, maybe before rows of this page.
				more = true
				break
			}
			if err != nil {
				return err
			}
			if !yield(item) {
				return nil
			}
		}
	}
	return nil
}

func (h Held) item(ctx context.Context, r datasets.KeptRow) (module.HeldItem, error) {
	out := HeldRow{
		ID: r.ID, DataSetID: r.DataSetID, DataSet: r.Name, Cells: r.Cells, WrittenBy: r.By, WorkflowID: r.WorkflowID,
		WrittenAt: r.WrittenAt, RemovedAt: r.RemovedAt,
	}
	if r.Waits {
		var err error
		if out.Waiting, err = h.s.HeldWaiting(ctx, r.ID); err != nil {
			return module.HeldItem{}, err
		}
	}
	return module.HeldItem{Cursor: r.ID.String(), People: []uuid.UUID{r.By}, Value: out}, nil
}
