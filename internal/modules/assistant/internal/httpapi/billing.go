// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/embeddings"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// GetAiBilling implements api.StrictServerInterface.
func (h *Handlers) GetAiBilling(ctx context.Context, _ api.GetAiBillingRequestObject) (api.GetAiBillingResponseObject, error) {
	p, err := h.billing.Policy(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetAiBilling200JSONResponse{Policy: api.AiBillingPolicy(p)}, nil
}

// SetAiBilling implements api.StrictServerInterface.
func (h *Handlers) SetAiBilling(ctx context.Context, r api.SetAiBillingRequestObject) (api.SetAiBillingResponseObject, error) {
	p, err := h.billing.SetPolicy(ctx, billing.Policy(r.Body.Policy))
	if err != nil {
		return nil, err
	}
	return api.SetAiBilling200JSONResponse{Policy: api.AiBillingPolicy(p)}, nil
}

// ListAiProviders implements api.StrictServerInterface.
func (h *Handlers) ListAiProviders(ctx context.Context, r api.ListAiProvidersRequestObject) (api.ListAiProvidersResponseObject, error) {
	keys, err := h.billing.Keys(ctx, billing.KeyFilter{Scope: runs.KeyScope(r.Params.Scope), ChannelID: (*uuid.UUID)(r.Params.ChannelId)})
	if err != nil {
		return nil, err
	}
	items := make([]api.AiProvider, len(keys))
	for i, k := range keys {
		items[i] = toKey(k)
	}
	return api.ListAiProviders200JSONResponse{Items: items}, nil
}

// CreateAiProvider implements api.StrictServerInterface.
func (h *Handlers) CreateAiProvider(ctx context.Context, r api.CreateAiProviderRequestObject) (api.CreateAiProviderResponseObject, error) {
	b := r.Body
	monthly, person, err := limits(b.MonthlyLimitUsd, b.PersonLimitUsd)
	if err != nil {
		return nil, err
	}
	in := billing.NewKey{
		Scope: runs.KeyScope(b.Scope), Provider: b.Provider, Secret: runs.Secret(maybe.Value(b.Key)), MonthlyLimit: monthly, PersonLimit: person,
	}
	if b.ChannelId != nil {
		in.ChannelID = uuid.UUID(*b.ChannelId)
	}
	k, err := h.billing.CreateKey(ctx, in)
	if err != nil {
		return nil, err
	}
	return api.CreateAiProvider201JSONResponse(toKey(k)), nil
}

// DeleteAiProvider implements api.StrictServerInterface.
func (h *Handlers) DeleteAiProvider(ctx context.Context, r api.DeleteAiProviderRequestObject) (api.DeleteAiProviderResponseObject, error) {
	if err := h.billing.DeleteKey(ctx, uuid.UUID(r.AiProviderId)); err != nil {
		return nil, err
	}
	return api.DeleteAiProvider204Response{}, nil
}

// ReplaceAiProviderSecret implements api.StrictServerInterface.
func (h *Handlers) ReplaceAiProviderSecret(ctx context.Context, r api.ReplaceAiProviderSecretRequestObject) (api.ReplaceAiProviderSecretResponseObject, error) {
	k, err := h.billing.ReplaceSecret(ctx, uuid.UUID(r.AiProviderId), runs.Secret(maybe.Value(r.Body.Key)))
	if err != nil {
		return nil, err
	}
	return api.ReplaceAiProviderSecret200JSONResponse(toKey(k)), nil
}

// SetAiProviderLimits implements api.StrictServerInterface.
func (h *Handlers) SetAiProviderLimits(ctx context.Context, r api.SetAiProviderLimitsRequestObject) (api.SetAiProviderLimitsResponseObject, error) {
	monthly, person, err := limits(r.Body.MonthlyLimitUsd, r.Body.PersonLimitUsd)
	if err != nil {
		return nil, err
	}
	k, err := h.billing.SetLimits(ctx, uuid.UUID(r.AiProviderId), monthly, person)
	if err != nil {
		return nil, err
	}
	return api.SetAiProviderLimits200JSONResponse(toKey(k)), nil
}

// ListAiPersonLimits implements api.StrictServerInterface.
func (h *Handlers) ListAiPersonLimits(ctx context.Context, _ api.ListAiPersonLimitsRequestObject) (api.ListAiPersonLimitsResponseObject, error) {
	all, err := h.billing.PersonLimits(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]api.AiPersonLimit, len(all))
	for i, l := range all {
		items[i] = toPersonLimit(l)
	}
	return api.ListAiPersonLimits200JSONResponse{Items: items}, nil
}

// SetAiPersonLimit implements api.StrictServerInterface.
func (h *Handlers) SetAiPersonLimit(ctx context.Context, r api.SetAiPersonLimitRequestObject) (api.SetAiPersonLimitResponseObject, error) {
	limit, err := billing.FromUSD(r.Body.MonthlyLimitUsd)
	if err != nil {
		return nil, err
	}
	l, err := h.billing.SetPersonLimit(ctx, uuid.UUID(r.UserId), limit)
	if err != nil {
		return nil, err
	}
	return api.SetAiPersonLimit200JSONResponse(toPersonLimit(l)), nil
}

// DeleteAiPersonLimit implements api.StrictServerInterface.
func (h *Handlers) DeleteAiPersonLimit(ctx context.Context, r api.DeleteAiPersonLimitRequestObject) (api.DeleteAiPersonLimitResponseObject, error) {
	if err := h.billing.DeletePersonLimit(ctx, uuid.UUID(r.UserId)); err != nil {
		return nil, err
	}
	return api.DeleteAiPersonLimit204Response{}, nil
}

// GetAiUsage implements api.StrictServerInterface.
func (h *Handlers) GetAiUsage(ctx context.Context, r api.GetAiUsageRequestObject) (api.GetAiUsageResponseObject, error) {
	month := h.billing.ThisMonth()
	if r.Params.Month != nil {
		parsed, err := time.Parse("2006-01", *r.Params.Month)
		if err != nil {
			return nil, fmt.Errorf("%w: month: YYYY-MM", assistant.ErrInvalidInput)
		}
		month = parsed
	}
	rows, err := h.billing.Usage(ctx, month, billing.Grouping(r.Params.By))
	if err != nil {
		return nil, err
	}
	items := make([]api.AiUsageRow, len(rows))
	for i, row := range rows {
		items[i] = api.AiUsageRow{
			Group: row.Group, Runs: row.Runs, InputTokens: row.InputTokens, OutputTokens: row.OutputTokens, CostUsd: row.Cost.USD(),
		}
		if row.Provider != "" {
			items[i].Provider = new(row.Provider)
		}
	}
	return api.GetAiUsage200JSONResponse{Month: month.Format("2006-01"), Items: items}, nil
}

func limits(monthly, person *float64) (*billing.Micros, *billing.Micros, error) {
	m, err := usd(monthly)
	if err != nil {
		return nil, nil, err
	}
	p, err := usd(person)
	return m, p, err
}

func usd(v *float64) (*billing.Micros, error) {
	if v == nil {
		return nil, nil
	}
	m, err := billing.FromUSD(*v)
	return &m, err
}

func toKey(k billing.KeyView) api.AiProvider {
	out := api.AiProvider{
		Id: types.UUID(k.ID), Scope: api.AiProviderScope(k.Scope), Provider: k.Provider, Last4: k.Last4,
		SpentThisMonthUsd: k.SpentThisMonth.USD(), CreatedAt: k.CreatedAt, UpdatedAt: k.UpdatedAt,
		MonthlyLimitUsd: dollars(k.MonthlyLimit), PersonLimitUsd: dollars(k.PersonLimit),
	}
	if k.Scope != runs.ScopeOrganization {
		out.OwnerId = new(types.UUID(k.OwnerID))
	}
	return out
}

func dollars(m *billing.Micros) *float64 {
	if m == nil {
		return nil
	}
	return new(m.USD())
}

func toPersonLimit(l billing.PersonLimit) api.AiPersonLimit {
	return api.AiPersonLimit{UserId: types.UUID(l.UserID), MonthlyLimitUsd: l.MonthlyLimit.USD(), UpdatedAt: l.UpdatedAt}
}

// GetAiSearch implements api.StrictServerInterface.
func (h *Handlers) GetAiSearch(ctx context.Context, _ api.GetAiSearchRequestObject) (api.GetAiSearchResponseObject, error) {
	m, err := h.billing.SearchModel(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetAiSearch200JSONResponse(toAiSearch(m)), nil
}

// SetAiSearch implements api.StrictServerInterface.
func (h *Handlers) SetAiSearch(ctx context.Context, r api.SetAiSearchRequestObject) (api.SetAiSearchResponseObject, error) {
	var in embeddings.SearchModel
	if r.Body.Model != nil {
		in = embeddings.SearchModel{Provider: r.Body.Model.Provider, Model: r.Body.Model.Id}
	}
	m, err := h.billing.SetSearchModel(ctx, in)
	if err != nil {
		return nil, err
	}
	return api.SetAiSearch200JSONResponse(toAiSearch(m)), nil
}

func toAiSearch(m embeddings.SearchModel) api.AiSearch {
	if !m.On() {
		return api.AiSearch{}
	}
	return api.AiSearch{Model: &api.AiSearchModel{Provider: m.Provider, Id: m.Model}}
}

// GetAiRunUse implements api.StrictServerInterface.
func (h *Handlers) GetAiRunUse(ctx context.Context, _ api.GetAiRunUseRequestObject) (api.GetAiRunUseResponseObject, error) {
	u, err := h.billing.RunUse(ctx)
	if err != nil {
		return nil, err
	}
	out := api.GetAiRunUse200JSONResponse{RunsPerPersonPerHour: u.PerPersonPerHour, People: make([]api.HourlyUse, len(u.People))}
	for i, p := range u.People {
		out.People[i] = api.HourlyUse{Id: types.UUID(p.PersonID), Used: p.Runs}
	}
	return out, nil
}
