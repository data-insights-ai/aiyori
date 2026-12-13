// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"bytes"
	"crypto/rand"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/devices"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// Claims at once, as the app login, hand out each one-time KeyPackage
// once, then the last resort, which stays.
func TestClaimKeyPackagesAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {})).Devices()
	ctx := t.Context()
	now := time.Now().UTC()
	device := devices.Device{
		ID: uuid.NewV7(), UserID: uuid.NewV7(), Name: "laptop",
		SignatureKey: random(32), Certificate: random(64), CreatedAt: now,
	}
	if err := store.InsertDevice(ctx, device); err != nil {
		t.Fatal(err)
	}
	const once = 8
	packages := make([][]byte, once)
	for i := range packages {
		packages[i] = random(64)
	}
	last := random(64)
	if err := store.AddKeyPackages(ctx, device.ID, packages, last, now); err != nil {
		t.Fatal(err)
	}

	claimed := make([][]byte, once)
	var wg sync.WaitGroup
	errs := make(chan error, once)
	for i := range once {
		wg.Go(func() {
			kp, err := store.ClaimKeyPackage(ctx, device.ID)
			if err != nil {
				errs <- err
			}
			claimed[i] = kp
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, kp := range claimed {
		if bytes.Equal(kp, last) || seen[string(kp)] {
			t.Fatalf("a claim got the last resort or a KeyPackage twice while one-time ones were left")
		}
		seen[string(kp)] = true
	}
	for range 2 {
		kp, err := store.ClaimKeyPackage(ctx, device.ID)
		if err != nil || !bytes.Equal(kp, last) {
			t.Fatalf("after the one-time KeyPackages, want the last resort, got err %v", err)
		}
	}
	if n, err := store.CountKeyPackages(ctx, device.ID); err != nil || n != 0 {
		t.Fatalf("one-time KeyPackages left: %d, %v", n, err)
	}
}

func random(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}
