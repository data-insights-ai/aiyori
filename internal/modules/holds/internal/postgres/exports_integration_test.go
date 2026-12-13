// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/holds"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/export"
)

// noRecipients tells no compliance account.
type noRecipients struct{}

func (noRecipients) ComplianceIDs(context.Context) ([]uuid.UUID, error) { return nil, nil }

// A download at the edge of export.Keep wins over the expiry that read
// the export ready before it: the expiry waits for the download's lock,
// sees it downloaded and leaves its file to the download.
func TestADownloadAtTheEdgeOfKeepKeepsItsFile(t *testing.T) {
	pool, s, x, _ := stores(t)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Microsecond)
	h := aHold(now)
	if err := s.InTx(ctx, func(ctx context.Context, tx holds.Store) error { return tx.InsertHold(ctx, h) }); err != nil {
		t.Fatal(err)
	}
	e := export.Export{
		ID: uuid.NewV7(), HoldID: h.ID, State: export.StateReady,
		RequestedBy: h.CreatedBy, RequestedAt: now, FinishedAt: now, Parts: 1, Size: 4, SHA256: "ab",
	}
	// An export is inserted as asked and finished by SaveExport, as its job
	// finishes it: InsertExport keeps no finish.
	if err := x.InTx(ctx, func(ctx context.Context, tx export.Store) error {
		if err := tx.InsertExport(ctx, e); err != nil {
			return err
		}
		return tx.SaveExport(ctx, e)
	}); err != nil {
		t.Fatal(err)
	}
	blobs := membackend.New()
	part := "holds/exports/" + e.ID.String() + "/000000"
	if err := blobs.Put(ctx, part, strings.NewReader("data"), storage.ObjectMeta{}); err != nil {
		t.Fatal(err)
	}
	service := export.NewService(export.Ports{Store: x, Blobs: blobs, Recipients: noRecipients{}})

	download, err := pool.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = download.Rollback(context.WithoutCancel(ctx)) }()
	_, err = download.Exec(ctx, "UPDATE holds.exports SET state = 'downloaded', downloaded_by = $2, downloaded_at = $3 WHERE id = $1", e.ID, h.CreatedBy, now)
	if err != nil {
		t.Fatal(err)
	}
	expired := make(chan error, 1)
	go func() {
		_, err := service.Expire(ctx, now.Add(export.Keep+time.Minute))
		expired <- err
	}()
	testdb.AwaitLockWait(t, pool, 1)
	if err := download.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-expired; err != nil {
		t.Fatal(err)
	}
	if got, err := x.Export(ctx, e.ID); err != nil || got.State != export.StateDownloaded || got.Parts != 1 {
		t.Errorf("export %+v, %v; want downloaded with its file", got, err)
	}
	if r, _, err := blobs.Get(ctx, part); err != nil {
		t.Errorf("the expiry deleted the file a download reads: %v", err)
	} else {
		_ = r.Close()
	}
}
