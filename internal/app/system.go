// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"cmp"
	"context"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/app/clienterrors"
	"github.com/data-insights-ai/aiyori/internal/maybe"
)

// system answers the operations of the "system" tag. Module operations
// are answered by the modules' httpapi packages.
type system struct {
	version string
	reports *clienterrors.Service
}

func (s system) GetHealth(context.Context, api.GetHealthRequestObject) (api.GetHealthResponseObject, error) {
	return api.GetHealth200JSONResponse{Status: api.HealthStatusOk, Version: cmp.Or(s.version, "dev")}, nil
}

func (s system) ReportClientError(ctx context.Context, request api.ReportClientErrorRequestObject) (api.ReportClientErrorResponseObject, error) {
	b := request.Body
	err := s.reports.Report(ctx, clienterrors.Report{
		Kind: string(b.Kind), Name: maybe.Value(b.Name), Message: maybe.Value(b.Message), Stack: maybe.Value(b.Stack),
		Source: maybe.Value(b.Source), Page: maybe.Value(b.Page), Release: maybe.Value(b.Release), RequestID: maybe.Value(b.RequestId),
		Line: maybe.Value(b.Line), Column: maybe.Value(b.Column),
	})
	if err != nil {
		return nil, err
	}
	return api.ReportClientError204Response{}, nil
}
