// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package settings

import (
	"cmp"
	"os"
	"testing"

	"github.com/bds421/rho-kit/infra/storage/s3backend/v2"
	"github.com/bds421/rho-kit/infra/storage/storagetest/v2"
	"github.com/bds421/rho-kit/infra/v2/storage"
)

// rho-kit's conformance suite against both blob stores as serve builds
// them, encryption included: the disk and S3 on SeaweedFS from
// dev/test-services.yaml (TEST_S3_ENDPOINT overrides it). The suite
// removes what it writes, and the bucket goes with the test: SeaweedFS
// gives every bucket a collection with volumes of its own.
func TestBlobStoresConform(t *testing.T) {
	t.Run("disk", func(t *testing.T) {
		setStorageEnv(t, map[string]string{"STORAGE": "disk"})
		storagetest.BackendSuite(t, configuredBlobStore(t))
	})
	t.Run("s3", func(t *testing.T) {
		bucket := storagetest.NewS3Bucket(t, s3backend.Config{
			Bucket: "conformance", Region: "us-east-1", Endpoint: cmp.Or(os.Getenv("TEST_S3_ENDPOINT"), "http://127.0.0.1:58333"),
			ForcePathStyle: true, AllowInsecureEndpoint: true,
			// The loopback SeaweedFS's own test credentials.
			AccessKeyID: "aiyori-test", SecretAccessKey: "aiyori-test-only-not-a-secret",
		})
		setStorageEnv(t, map[string]string{
			"STORAGE":                            "s3",
			"STORAGE_S3_ENDPOINT":                bucket.Endpoint,
			"STORAGE_S3_REGION":                  bucket.Region,
			"STORAGE_S3_BUCKET":                  bucket.Bucket,
			"STORAGE_S3_FORCE_PATH_STYLE":        "true",
			"STORAGE_S3_ALLOW_INSECURE_ENDPOINT": "true",
			"STORAGE_S3_ACCESS_KEY_ID":           bucket.AccessKeyID,
			"STORAGE_S3_SECRET_ACCESS_KEY":       bucket.SecretAccessKey,
		})
		storagetest.BackendSuite(t, configuredBlobStore(t))
	})
}

func configuredBlobStore(t *testing.T) storage.Storage {
	t.Helper()
	cfg, err := LoadStorage(StorageKeyed)
	if err != nil {
		t.Fatal(err)
	}
	blobs, err := cfg.BlobStore(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return blobs
}
