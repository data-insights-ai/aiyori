// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the audit operations of api/openapi.yaml. A
// handler only translates between HTTP and audit.Service, which checks
// that the caller is an admin.
package httpapi

import (
	"context"
	"encoding/csv"
	"encoding/json/v2"
	"errors"
	"io"
	"iter"
	"net/http"
	"strings"
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/maybe"
)

// Handlers implements the audit part of api.StrictServerInterface.
type Handlers struct{ service *audit.Service }

// NewHandlers returns the handlers for service.
func NewHandlers(service *audit.Service) *Handlers { return &Handlers{service: service} }

// ListAuditEvents implements api.StrictServerInterface.
func (h *Handlers) ListAuditEvents(ctx context.Context, r api.ListAuditEventsRequestObject) (api.ListAuditEventsResponseObject, error) {
	p := r.Params
	limit := 50
	if p.Limit != nil {
		limit = *p.Limit
	}
	page, err := h.service.List(ctx, filter(p.Actor, p.Action, p.Since, p.Until), maybe.Value(p.Cursor), limit)
	if err != nil {
		return nil, err
	}
	out := api.AuditEventList{Items: make([]api.AuditEvent, len(page.Items)), RetentionDays: int(h.service.Retention() / (24 * time.Hour))}
	for i, e := range page.Items {
		out.Items[i] = toEvent(e)
	}
	if page.Next != "" {
		out.NextCursor = &page.Next
	}
	return api.ListAuditEvents200JSONResponse(out), nil
}

// ExportAuditEvents implements api.StrictServerInterface. The file is
// written while the log is read, a page at a time, so its size does not
// bound the api's memory.
func (h *Handlers) ExportAuditEvents(ctx context.Context, r api.ExportAuditEventsRequestObject) (api.ExportAuditEventsResponseObject, error) {
	p := r.Params
	events, err := h.service.Export(ctx, filter(p.Actor, p.Action, p.Since, p.Until))
	if err != nil {
		return nil, err
	}
	format := api.ExportAuditEventsParamsFormat("json")
	if p.Format != nil {
		format = *p.Format
	}
	write, contentType := writeJSON, "application/json"
	if format == "csv" {
		write, contentType = writeCSV, "text/csv; charset=utf-8"
	}
	body, w := io.Pipe()
	go func() { w.CloseWithError(write(w, events)) }()
	name := "audit-" + time.Now().UTC().Format("20060102T150405Z") + "." + string(format)
	return export{contentType: contentType, disposition: `attachment; filename="` + name + `"`, body: body}, nil
}

// export streams the file; the generated response would hold the JSON
// array in memory. The visitor closes the body, which stops the writer.
type export struct {
	contentType, disposition string
	body                     io.ReadCloser
}

// VisitExportAuditEventsResponse implements api.ExportAuditEventsResponseObject.
func (e export) VisitExportAuditEventsResponse(w http.ResponseWriter) error {
	defer func() { _ = e.body.Close() }()
	w.Header().Set("Content-Type", e.contentType)
	w.Header().Set("Content-Disposition", e.disposition)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, err := io.Copy(w, e.body)
	return err
}

func writeJSON(w io.Writer, events iter.Seq2[audit.Event, error]) error {
	sep := "["
	for e, err := range events {
		if err != nil {
			return err
		}
		raw, err := json.Marshal(toEvent(e))
		if err != nil {
			return err
		}
		if _, err := io.WriteString(w, sep); err != nil {
			return err
		}
		if _, err := w.Write(raw); err != nil {
			return err
		}
		sep = ","
	}
	if sep == "[" {
		_, err := io.WriteString(w, "[]")
		return err
	}
	_, err := io.WriteString(w, "]")
	return err
}

var csvHeader = []string{"id", "at", "actor", "keyId", "action", "target", "outcome", "ip", "requestId", "details"}

// csvTruncated is the last row of a CSV export whose database read failed
// mid-export: the status line was sent already, so the file itself has to
// say it is incomplete. A JSON export is left without its closing bracket.
// A passed transfer deadline fails the writes too, so the client sees an
// aborted stream rather than this row.
const csvTruncated = "# truncated: the export stopped before its end"

// writeCSV writes one row per entry after the header.
func writeCSV(w io.Writer, events iter.Seq2[audit.Event, error]) error {
	out := csv.NewWriter(w)
	if err := out.Write(csvHeader); err != nil {
		return err
	}
	for e, err := range events {
		if err != nil {
			_ = out.Write([]string{csvTruncated})
			out.Flush()
			return err
		}
		details, err := json.Marshal(e.Details)
		if err != nil {
			return err
		}
		row := []string{e.ID, e.At.UTC().Format(time.RFC3339Nano), optional(e.Actor), optional(e.KeyID), string(e.Action),
			e.Target, string(e.Outcome), e.IP, e.RequestID, string(details)}
		for i := range row {
			row[i] = cell(row[i])
		}
		if err := out.Write(row); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// cell keeps a spreadsheet from reading a value as a formula (CSV
// injection): such a value gets a leading apostrophe.
func cell(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

func optional(id uuid.UUID) string {
	if id == (uuid.UUID{}) {
		return ""
	}
	return id.String()
}

func filter(actor *types.UUID, action *api.AuditAction, since, until *time.Time) audit.Filter {
	var f audit.Filter
	if actor != nil {
		f.Actor = uuid.UUID(*actor)
	}
	if action != nil {
		f.Action = audit.Action(*action)
	}
	if since != nil {
		f.Since = *since
	}
	if until != nil {
		f.Until = *until
	}
	return f
}

func toEvent(e audit.Event) api.AuditEvent {
	out := api.AuditEvent{
		Id: e.ID, At: e.At, Action: api.AuditAction(e.Action), Target: e.Target,
		Outcome: api.AuditEventOutcome(e.Outcome), Details: e.Details,
	}
	if e.Actor != (uuid.UUID{}) {
		out.Actor = new(types.UUID(e.Actor))
	}
	if e.KeyID != (uuid.UUID{}) {
		out.KeyId = new(types.UUID(e.KeyID))
	}
	if e.IP != "" {
		out.Ip = &e.IP
	}
	if e.RequestID != "" {
		out.RequestId = &e.RequestID
	}
	return out
}

// Status is the HTTP status of an audit error, and false for an error that
// is not the module's.
func Status(err error) (int, bool) {
	if errors.Is(err, audit.ErrInvalidInput) {
		return http.StatusUnprocessableEntity, true
	}
	return 0, false
}

// Detail reports whether an error's text may reach the client: it names
// the filter field.
func Detail(err error) bool { return errors.Is(err, audit.ErrInvalidInput) }
