// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"testing"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/holds"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/holdstest"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/export"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/httpapi"
)

// A compliance account creates, reads, lists, changes and releases a hold
// through the operations, which name its channels.
func TestTheOperationsManageAHold(t *testing.T) {
	h := holdstest.NewHarness(t)
	ops := httpapi.NewHandlers(h.Holds, h.Exports)
	clara, _ := h.Compliance()
	ada, adaID := h.Person(identity.RoleMember, "Ada")
	room := h.Channel(ada, "deal", chat.KindPrivate)
	created, err := ops.CreateHold(clara, api.CreateHoldRequestObject{Body: &api.HoldInput{
		Matter: "Acme", Custodians: []types.UUID{types.UUID(adaID)}, Channels: []types.UUID{types.UUID(room.ID)}, Reason: "expected claim",
	}})
	apitest.Answer(t, created)
	if err != nil {
		t.Fatal(err)
	}
	hold := api.Hold(created.(api.CreateHold201JSONResponse))
	if len(hold.Channels) != 1 || hold.Channels[0].Name != "deal" ||
		hold.Channels[0].Kind != api.HoldChannelKindPrivate || hold.Custodians[0].Email != "ada@example.com" {
		t.Fatalf("hold %+v", hold)
	}
	list, err := ops.ListHolds(clara, api.ListHoldsRequestObject{})
	apitest.Answer(t, list)
	if err != nil || len(list.(api.ListHolds200JSONResponse).Items) != 1 {
		t.Fatalf("list %+v, %v", list, err)
	}
	updated, err := ops.UpdateHold(clara, api.UpdateHoldRequestObject{HoldId: hold.Id, Body: &api.HoldUpdate{
		Matter: "Acme v. Example", Custodians: []types.UUID{types.UUID(adaID)}, Channels: []types.UUID{}, Reason: "narrower", Version: hold.Version,
	}})
	apitest.Answer(t, updated)
	if err != nil || api.Hold(updated.(api.UpdateHold200JSONResponse)).Matter != "Acme v. Example" {
		t.Fatalf("update %+v, %v", updated, err)
	}
	released, err := ops.ReleaseHold(clara, api.ReleaseHoldRequestObject{HoldId: hold.Id, Body: &api.HoldReason{Reason: "settled"}})
	apitest.Answer(t, released)
	if err != nil || api.Hold(released.(api.ReleaseHold200JSONResponse)).Active {
		t.Fatalf("release %+v, %v", released, err)
	}
	found, err := ops.SearchHoldChannels(clara, api.SearchHoldChannelsRequestObject{Params: api.SearchHoldChannelsParams{Q: new("de")}})
	apitest.Answer(t, found)
	if err != nil || len(found.(api.SearchHoldChannels200JSONResponse).Items) != 1 {
		t.Errorf("channels %+v, %v", found, err)
	}
}

// An export is asked for, written and downloaded once through the
// operations; the key that verifies it is there too.
func TestTheOperationsExportAHold(t *testing.T) {
	h := holdstest.NewHarness(t)
	ops := httpapi.NewHandlers(h.Holds, h.Exports)
	clara, _ := h.Compliance()
	_, adaID := h.Person(identity.RoleMember, "Ada")
	hold, err := h.Holds.Create(clara, holds.Definition{Matter: "m", Custodians: []uuid.UUID{adaID}}, "r")
	if err != nil {
		t.Fatal(err)
	}
	id := types.UUID(hold.ID)
	asked, err := ops.CreateHoldExport(clara, api.CreateHoldExportRequestObject{HoldId: id, Body: &api.HoldReason{Reason: "counsel"}})
	apitest.Answer(t, asked)
	if err != nil {
		t.Fatal(err)
	}
	e := api.HoldExport(asked.(api.CreateHoldExport202JSONResponse))
	if _, err := h.Exports.Run(t.Context(), uuid.UUID(e.Id)); err != nil {
		t.Fatal(err)
	}
	got, err := ops.DownloadHoldExport(clara, api.DownloadHoldExportRequestObject{HoldId: id, ExportId: e.Id, Body: &api.HoldReason{Reason: "counsel"}})
	apitest.Answer(t, got)
	if err != nil {
		t.Fatal(err)
	}
	zip := got.(api.DownloadHoldExport200ApplicationzipResponse)
	body, _ := io.ReadAll(zip.Body)
	_ = zip.Body.(io.Closer).Close()
	keyAnswer, err := ops.GetHoldExportKey(clara, api.GetHoldExportKeyRequestObject{})
	apitest.Answer(t, keyAnswer)
	if err != nil {
		t.Fatal(err)
	}
	if key := keyAnswer.(api.GetHoldExportKey200JSONResponse); key.KeyId != h.Signer.KeyID() || int64(len(body)) != zip.ContentLength {
		t.Errorf("key %+v, %d bytes of %d", key, len(body), zip.ContentLength)
	}
	if _, err := export.Verify(bytes.NewReader(body), int64(len(body)), h.Signer.Public()); err != nil {
		t.Error(err)
	}
	listed, err := ops.ListHoldExports(clara, api.ListHoldExportsRequestObject{HoldId: id})
	apitest.Answer(t, listed)
	if err != nil || listed.(api.ListHoldExports200JSONResponse).Items[0].State != api.HoldExportStateDownloaded {
		t.Errorf("exports %+v, %v", listed, err)
	}
	downloadHoldExport, err := ops.DownloadHoldExport(clara,
		api.DownloadHoldExportRequestObject{HoldId: id, ExportId: e.Id, Body: &api.HoldReason{Reason: "again"}})
	apitest.Answer(t, downloadHoldExport)
	if status, _ := httpapi.Status(err); status != http.StatusGone {
		t.Errorf("a second download: %d, %v", status, err)
	}
}

// The module's errors map to statuses that say what went wrong.
func TestTheErrorsMapToStatuses(t *testing.T) {
	for err, want := range map[error]int{
		holds.ErrInvalidInput: http.StatusUnprocessableEntity, holds.ErrNotFound: http.StatusNotFound, holds.ErrForbidden: http.StatusForbidden,
		holds.ErrConflict: http.StatusConflict, export.ErrNotReady: http.StatusConflict, export.ErrGone: http.StatusGone,
	} {
		if got, ok := httpapi.Status(err); !ok || got != want {
			t.Errorf("%v: %d", err, got)
		}
	}
	if _, ok := httpapi.Status(errors.New("other")); ok {
		t.Error("another error mapped")
	}
}

// A custodian's export names the holds that name them, as the contract
// describes it.
func TestAPersonsExportNamesTheirHolds(t *testing.T) {
	h := holdstest.NewHarness(t)
	clara, _ := h.Compliance()
	_, adaID := h.Person(identity.RoleMember, "Ada")
	if _, err := h.Holds.Create(clara, holds.Definition{Matter: "m", Custodians: []uuid.UUID{adaID}}, "r"); err != nil {
		t.Fatal(err)
	}
	data := moduletest.Export(t, "holds", httpapi.Personal(h.Holds, h.Exports, h.Members), adaID)
	if len(data.LegalHolds) != 1 || data.LegalHolds[0].Matter != "m" {
		t.Errorf("export %+v", data.LegalHolds)
	}
}
