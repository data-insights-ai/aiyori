// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"
	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/imports"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/importstest"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/people"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/steps"
)

type admins struct{ imports.People }

// grace is the one account people may go to.
var grace = identity.User{ID: uuid.NewV7(), Kind: identity.KindPerson, Role: identity.RoleMember, Email: "grace@example.org", DisplayName: "Grace Hopper"}

func (admins) ImportTargets(context.Context) ([]identity.User, error) {
	return []identity.User{grace}, nil
}

func (admins) ImportTargetsOf(_ context.Context, ids []uuid.UUID) ([]identity.User, error) {
	if slices.Contains(ids, grace.ID) {
		return []identity.User{grace}, nil
	}
	return nil, nil
}

func archive(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("export.jsonl")
	_, _ = fmt.Fprint(w, `{"type":"version","version":1}`+"\n"+`{"type":"team","team":{"name":"acme","display_name":"Acme"}}`+"\n"+
		`{"type":"bot","bot":{"username":"ci","display_name":"CI"}}`+"\n"+
		`{"type":"user","user":{"username":"ghopper","email":"g.hopper@old.example.org","first_name":"Grace","last_name":"Hopper","teams":[{"name":"acme"}]}}`)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// An upload answers the import analyzing; once read, the import names
// its teams and bots, a start with another team is 422, and an unknown
// cursor too.
func TestTheImportOperations(t *testing.T) {
	store := importstest.NewStore()
	mapping := people.New(store.People(), admins{}, &audittest.Recorder{})
	ports := imports.Ports{Store: store, Blobs: membackend.New(), People: admins{}, Mapping: mapping, Audit: &audittest.Recorder{}, Detect: http.DetectContentType}
	service, ctx := imports.NewService(ports, imports.DefaultSettings),
		identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin, SessionID: uuid.NewV7()})
	stepper := steps.New(service, ports, imports.DefaultSettings)
	h := httpapi.NewHandlers(service, mapping)
	created, err := h.CreateImport(ctx, api.CreateImportRequestObject{Body: bytes.NewReader(archive(t))})
	apitest.Answer(t, created)
	if err != nil {
		t.Fatal(err)
	}
	run := api.Import(created.(api.CreateImport201JSONResponse))
	if run.State != api.ImportStateAnalyzing || run.ArchiveSize == 0 {
		t.Fatalf("created %+v", run)
	}
	for queued := store.TakeQueued(); len(queued) > 0; queued = store.TakeQueued() { // the copy of the JSONL file, then its reading
		for _, id := range queued {
			if err := stepper.Step(t.Context(), id); err != nil {
				t.Fatal(err)
			}
		}
	}
	got, err := h.GetImport(ctx, api.GetImportRequestObject{ImportId: run.Id})
	apitest.Answer(t, got)
	if err != nil {
		t.Fatal(err)
	}
	read := api.Import(got.(api.GetImport200JSONResponse))
	if read.State != api.ImportStateReady || len(read.Teams) != 1 || read.Teams[0].DisplayName != "Acme" || len(read.Bots) != 1 || read.Problems == nil {
		t.Errorf("read %+v", read)
	}
	checkPeople(t, h, ctx, run.Id)
	startImport, err := h.StartImport(ctx, api.StartImportRequestObject{ImportId: run.Id, Body: &api.StartImportJSONRequestBody{Team: "other"}})
	apitest.Answer(t, startImport)
	if status, _ := httpapi.Status(err); status != http.StatusUnprocessableEntity || !httpapi.Detail(err) {
		t.Errorf("an unknown team: %d %v", status, err)
	}
	checkListAndDelete(t, h, ctx, run.Id)
}

// checkListAndDelete: a bad cursor is refused, the list shows the import,
// and once deleted it is not found.
func checkListAndDelete(t *testing.T, h *httpapi.Handlers, ctx context.Context, id types.UUID) {
	t.Helper()
	bad := "not-a-cursor"
	listImports, err := h.ListImports(ctx, api.ListImportsRequestObject{Params: api.ListImportsParams{Cursor: &bad}})
	apitest.Answer(t, listImports)
	if !errors.Is(err, imports.ErrInvalidInput) {
		t.Errorf("a bad cursor: %v", err)
	}
	list, err := h.ListImports(ctx, api.ListImportsRequestObject{})
	apitest.Answer(t, list)
	if err != nil || len(list.(api.ListImports200JSONResponse).Items) != 1 {
		t.Errorf("list %+v, %v", list, err)
	}
	deleteImport, err := h.DeleteImport(ctx, api.DeleteImportRequestObject{ImportId: id})
	apitest.Answer(t, deleteImport)
	if err != nil {
		t.Fatal(err)
	}
	getImport, err := h.GetImport(ctx, api.GetImportRequestObject{ImportId: id})
	apitest.Answer(t, getImport)
	if func() int { s, _ := httpapi.Status(err); return s }() != http.StatusNotFound {
		t.Errorf("a deleted import: %v", err)
	}
}

// The People step: Grace, under another address, is a new account with
// her name's account as a match until she is mapped onto it; an account
// no one may go to is 422, and a cursor of another list too.
func checkPeople(t *testing.T, h *httpapi.Handlers, ctx context.Context, id types.UUID) {
	t.Helper()
	team := "acme"
	got, err := h.ListImportPeople(ctx, api.ListImportPeopleRequestObject{ImportId: id, Params: api.ListImportPeopleParams{Team: &team}})
	apitest.Answer(t, got)
	if err != nil {
		t.Fatal(err)
	}
	page := api.ImportPersonList(got.(api.ListImportPeople200JSONResponse))
	if len(page.Items) != 1 || page.NextCursor != nil || !newSuggestedByName(page.Items[0], grace.ID, "Grace Hopper") {
		t.Fatalf("people %+v", page)
	}
	other := types.UUID(uuid.NewV7())
	mapImportPeople, err := h.MapImportPeople(ctx,
		api.MapImportPeopleRequestObject{ImportId: id, Body: &api.MapImportPeopleJSONRequestBody{Items: []api.ImportPersonMapping{
			{Username: "ghopper", Action: api.ImportPersonActionAccount, AccountId: &other},
		}}})
	apitest.Answer(t, mapImportPeople)
	if status, _ := httpapi.Status(err); status != http.StatusUnprocessableEntity {
		t.Errorf("an account no one may go to: %d %v", status, err)
	}
	mapImportPeople, err = h.MapImportPeople(ctx,
		api.MapImportPeopleRequestObject{ImportId: id, Body: &api.MapImportPeopleJSONRequestBody{Items: []api.ImportPersonMapping{
			{Username: "ghopper", Action: api.ImportPersonActionAccount, AccountId: &page.Items[0].Match.AccountId},
		}}})
	apitest.Answer(t, mapImportPeople)
	if err != nil {
		t.Fatal(err)
	}
	got, _ = h.ListImportPeople(ctx, api.ListImportPeopleRequestObject{ImportId: id})
	apitest.Answer(t, got)
	if p := got.(api.ListImportPeople200JSONResponse).Items[0]; p.Action != api.ImportPersonActionAccount || p.Suggested || *p.AccountId != types.UUID(grace.ID) {
		t.Errorf("mapped %+v", p)
	}
	bad := "not-a-cursor"
	listImportPeople, err := h.ListImportPeople(ctx, api.ListImportPeopleRequestObject{ImportId: id, Params: api.ListImportPeopleParams{Cursor: &bad}})
	apitest.Answer(t, listImportPeople)
	if !errors.Is(err, imports.ErrInvalidInput) {
		t.Errorf("a bad cursor: %v", err)
	}
}

// newSuggestedByName reports whether p comes new, without an account, and
// its suggested match is the account id of that name, found by the name.
func newSuggestedByName(p api.ImportPerson, id uuid.UUID, name string) bool {
	m := p.Match
	return p.Action == api.ImportPersonActionNew && p.AccountId == nil && p.Suggested &&
		m != nil && m.AccountId == types.UUID(id) && *m.AccountName == name && m.By == api.ImportPersonMatchByName
}
