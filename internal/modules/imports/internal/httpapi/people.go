// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/imports"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/people"
)

// ListImportPeople implements api.StrictServerInterface.
func (h *Handlers) ListImportPeople(ctx context.Context, r api.ListImportPeopleRequestObject) (api.ListImportPeopleResponseObject, error) {
	team, cursor, limit := "", "", 0
	if r.Params.Team != nil {
		team = *r.Params.Team
	}
	if r.Params.Cursor != nil {
		cursor = *r.Params.Cursor
	}
	if r.Params.Limit != nil {
		limit = *r.Params.Limit
	}
	page, err := h.people.People(ctx, uuid.UUID(r.ImportId), team, cursor, limit)
	if err != nil {
		return nil, err
	}
	items, next := module.AnswerPage(page, toPerson)
	return api.ListImportPeople200JSONResponse(api.ImportPersonList{Items: items, NextCursor: next}), nil
}

// MapImportPeople implements api.StrictServerInterface.
func (h *Handlers) MapImportPeople(ctx context.Context, r api.MapImportPeopleRequestObject) (api.MapImportPeopleResponseObject, error) {
	ms := make([]people.Mapping, len(r.Body.Items))
	for i, m := range r.Body.Items {
		ms[i] = people.Mapping{Username: m.Username, Action: imports.Action(m.Action)}
		if m.AccountId != nil {
			ms[i].AccountID = uuid.UUID(*m.AccountId)
		}
	}
	if err := h.people.Map(ctx, uuid.UUID(r.ImportId), ms); err != nil {
		return nil, err
	}
	return api.MapImportPeople204Response{}, nil
}

func toPerson(p people.Person) api.ImportPerson {
	out := api.ImportPerson{
		Username: p.Username, DisplayName: p.DisplayName, Teams: append([]string{}, p.Teams...), Deactivated: p.Deactivated,
		Action: api.ImportPersonAction(p.Action), Suggested: p.Suggested, Kept: p.Kept,
	}
	if p.Email != "" {
		out.Email = &p.Email
	}
	if p.Match != nil {
		m := api.ImportPersonMatch{AccountId: types.UUID(p.Match.AccountID), By: api.ImportPersonMatchBy(p.Match.By)}
		if p.Match.AccountName != "" {
			m.AccountName = &p.Match.AccountName
		}
		out.Match = &m
	}
	if p.Action == imports.ActionAccount {
		id := types.UUID(p.AccountID)
		out.AccountId = &id
		if p.AccountName != "" {
			out.AccountName = &p.AccountName
		}
	}
	return out
}
