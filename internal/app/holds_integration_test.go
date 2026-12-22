// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package app

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/v2"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/oapi-codegen/runtime/types"
	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/compliance"
	"github.com/data-insights-ai/aiyori/internal/identity"
	identitypostgres "github.com/data-insights-ai/aiyori/internal/identity/postgres"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// The ticket's acceptance (V2-4) on a real database, wired as serve wires
// it: a held channel's and a held person's messages survive a deletion,
// the person's erasure and the retention sweep; the hold's export holds
// every held message and file and verifies against its signed manifest;
// releasing the hold lets the next sweep remove them; every step is in
// the audit log.
func TestALegalHoldKeepsAndExportsInPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	now := time.Now()
	w := complianceOn(t, pool, func() time.Time { return now })
	clara, ada, bob := person(t, pool, identity.RoleCompliance), person(t, pool, identity.RoleMember), person(t, pool, identity.RoleMember)
	asAda, asBob, asClara := as(ada, identity.RoleMember), as(bob, identity.RoleMember), as(clara, identity.RoleCompliance)
	general := must(w.parts.Channels.CreateChannel(asBob, channels.NewChannel{Name: "general", Kind: chat.KindPublic}))(t)
	deal := must(w.parts.Channels.CreateChannel(asBob, channels.NewChannel{Name: "deal", Kind: chat.KindPrivate}))(t)
	must(w.parts.Channels.Join(asAda, general.ID))(t)
	file := must(w.parts.Files.Upload(asAda, general.ID, chat.Upload{Name: "terms.txt", ContentType: "text/plain", Body: strings.NewReader("the terms")}))(t)
	adas := must(w.parts.Messages.Post(asAda, general.ID, chat.NewMessage{Markdown: "ada's terms", AttachmentIDs: []uuid.UUID{file.ID}}))(t)
	inDeal := must(w.parts.Messages.Post(asBob, deal.ID, chat.NewMessage{Markdown: "in the deal"}))(t)
	alone := must(w.parts.Messages.Post(asBob, general.ID, chat.NewMessage{Markdown: "bob alone"}))(t)

	ops := holdsOps(t, w.built)
	hold := must(ops.CreateHold(asClara, api.CreateHoldRequestObject{Body: &api.HoldInput{
		Matter: "Acme v. Example", Custodians: []types.UUID{types.UUID(ada)}, Channels: []types.UUID{types.UUID(deal.ID)}, Reason: "claim expected",
	}}))(t).(api.CreateHold201JSONResponse)
	if err := w.parts.Messages.Delete(asAda, adas.ID); err != nil {
		t.Fatal(err)
	}
	admin := as(uuid.NewV7(), identity.RoleAdmin)
	kept, err := w.policies.DeleteAccount(admin, ada)
	if err != nil || !slices.ContainsFunc(kept, func(k compliance.Kept) bool { return k.Item == compliance.KeptCustodian }) {
		t.Fatalf("the erasure kept %v, %v; want the custodian named", kept, err)
	}
	if _, err := w.policies.SetPolicy(admin, compliance.Policy{MessageDays: 30, NotificationReadDays: 30, NotificationDays: 30}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(40 * compliance.Day)
	if _, err := w.policies.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if left := stored(t, pool, adas.ID, inDeal.ID, alone.ID); !slices.Equal(left, sortedIDs(adas.ID, inDeal.ID)) {
		t.Fatalf("under the hold the sweep left %v; want ada's and the deal's message", left)
	}
	// The sweep copied the membership entries of what the hold covers, Ada's
	// joining the channel she wrote in among them (docs/explanation/legal-holds.md).
	var joined int
	err = pool.Pool().QueryRow(t.Context(),
		"SELECT count(*) FROM holds.member_changes WHERE channel_id = $1 AND user_id = $2 AND added", general.ID, ada).Scan(&joined)
	if err != nil || joined != 1 {
		t.Errorf("the hold kept %d of Ada's joins, %v", joined, err)
	}

	paths := verifiedExport(t, w, exportHold(t, pool, w.built, asClara, hold.Id), adas.ID, inDeal.ID)
	if !slices.ContainsFunc(paths, func(p string) bool { return strings.HasPrefix(p, "files/"+file.ID.String()+"/") }) {
		t.Errorf("the file is not in %v", paths)
	}

	must(ops.ReleaseHold(asClara, api.ReleaseHoldRequestObject{HoldId: hold.Id, Body: &api.HoldReason{Reason: "settled"}}))(t)
	if _, err := w.policies.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if left := stored(t, pool, adas.ID, inDeal.ID); len(left) != 0 {
		t.Errorf("after the release the sweep left %v", left)
	}
	checkHoldAudit(t, w.audits, uuid.UUID(hold.Id))
}

// holdsOps are the holds module's operations as serve answers them.
func holdsOps(t *testing.T, built []module.Built) api.HoldsOperations {
	t.Helper()
	for _, b := range built {
		if part, ok := b.API.(api.HoldsPart); ok {
			return part.HoldsOperations
		}
	}
	t.Fatal("no holds module")
	return nil
}

// exportHold asks for the hold's export, lets the api's River client of
// the modules' queues work it, and downloads it.
func exportHold(t *testing.T, pool *pgxbackend.Pool, built []module.Built, ctx context.Context, holdID types.UUID) []byte {
	t.Helper()
	var jobs []module.Jobs
	for _, b := range built {
		jobs = append(jobs, b.Jobs...)
	}
	client, err := featureClient(pool, jobs, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	ended, cancel := client.Subscribe(river.EventKindJobCompleted, river.EventKindJobFailed)
	defer cancel()
	if err := client.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Stop(context.WithoutCancel(t.Context())) }()
	ops := holdsOps(t, built)
	reason := &api.HoldReason{Reason: "for counsel"}
	request := api.CreateHoldExportRequestObject{HoldId: holdID, Body: reason}
	asked := must(ops.CreateHoldExport(ctx, request))(t).(api.CreateHoldExport202JSONResponse)
	select {
	case e := <-ended:
		if e.Kind != river.EventKindJobCompleted {
			t.Fatalf("the export's job %s", e.Kind)
		}
	case <-t.Context().Done():
		t.Fatal("the export's job never ended")
	}
	download := api.DownloadHoldExportRequestObject{HoldId: holdID, ExportId: asked.Id, Body: reason}
	got := must(ops.DownloadHoldExport(ctx, download))(t)
	body := got.(api.DownloadHoldExport200ApplicationzipResponse).Body
	defer func() { _ = body.(io.Closer).Close() }()
	return must(io.ReadAll(body))(t)
}

// verifiedExport checks the export as its recipient would, with the key
// the API names and nothing of the module's: the manifest's signature,
// then every file against its hash; it finds the messages in it and
// returns the manifest's paths.
func verifiedExport(t *testing.T, w complianceWorld, body []byte, messages ...uuid.UUID) []string {
	t.Helper()
	officer := as(person(t, w.pool, identity.RoleCompliance), identity.RoleCompliance)
	key := must(holdsOps(t, w.built).GetHoldExportKey(officer, api.GetHoldExportKeyRequestObject{}))(t).(api.GetHoldExportKey200JSONResponse)
	pub := must(base64.StdEncoding.DecodeString(key.PublicKey))(t)
	z := must(zip.NewReader(bytes.NewReader(body), int64(len(body))))(t)
	manifest, sig := zipEntry(t, z, "manifest.json"), zipEntry(t, z, "manifest.sig")
	if !ed25519.Verify(pub, manifest, sig) {
		t.Fatal("the manifest's signature does not verify")
	}
	var m struct {
		Files []struct {
			Path   string `json:"path"`
			SHA256 string `json:"sha256"`
		} `json:"files"`
	}
	if err := json.Unmarshal(manifest, &m); err != nil {
		t.Fatal(err)
	}
	var paths []string
	var content []byte // the files unpacked, as the entries are compressed
	for _, f := range m.Files {
		entry := zipEntry(t, z, f.Path)
		if sum := sha256.Sum256(entry); hex.EncodeToString(sum[:]) != f.SHA256 {
			t.Errorf("%s does not match its hash", f.Path)
		}
		paths, content = append(paths, f.Path), append(content, entry...)
	}
	for _, id := range messages {
		if !bytes.Contains(content, []byte(id.String())) {
			t.Errorf("message %s is not in the export", id)
		}
	}
	return paths
}

func zipEntry(t *testing.T, z *zip.Reader, name string) []byte {
	t.Helper()
	f := must(z.Open(name))(t)
	defer func() { _ = f.Close() }()
	return must(io.ReadAll(f))(t)
}

// stored are those of ids chat still stores, sorted.
func stored(t *testing.T, pool *pgxbackend.Pool, ids ...uuid.UUID) []uuid.UUID {
	t.Helper()
	rows, err := pool.Pool().Query(t.Context(), "SELECT id FROM chat.messages WHERE id = ANY($1) ORDER BY id", ids)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		out = append(out, id)
	}
	return out
}

func sortedIDs(ids ...uuid.UUID) []uuid.UUID {
	slices.SortFunc(ids, uuid.UUID.Compare)
	return ids
}

// checkHoldAudit finds every step of the hold in the audit log.
func checkHoldAudit(t *testing.T, audits *audit.Service, holdID uuid.UUID) {
	t.Helper()
	var got []audit.Action
	for e, err := range must(audits.Export(as(uuid.NewV7(), identity.RoleAdmin), audit.Filter{}))(t) {
		if err != nil {
			t.Fatal(err)
		}
		if e.Target == "holds/"+holdID.String() {
			got = append(got, e.Action)
		}
	}
	for _, want := range []audit.Action{audit.HoldCreated, audit.HoldExportRequested, audit.HoldExportFinished, audit.HoldExportDownloaded, audit.HoldReleased} {
		if !slices.Contains(got, want) {
			t.Errorf("the audit log lacks %s: %v", want, got)
		}
	}
}

func as(id uuid.UUID, role identity.Role) context.Context {
	return identity.WithPrincipal(context.Background(), identity.Principal{UserID: id, Role: role, SessionID: uuid.NewV7(), SignedInAt: time.Now()})
}

// person inserts an account of role.
func person(t *testing.T, pool *pgxbackend.Pool, role identity.Role) uuid.UUID {
	t.Helper()
	id := uuid.NewV7()
	if err := identitypostgres.NewStore(pool).InsertUser(t.Context(), identity.User{
		ID: id, Kind: identity.KindPerson, DisplayName: "P " + id.String()[:8], Email: id.String() + "@example.org", Role: role,
		Handle: slices.Repeat([]byte(uuid.NewV7().String()[:16]), 2), CreatedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	return id
}
