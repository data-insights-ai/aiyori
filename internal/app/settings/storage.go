// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package settings

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"strconv"
	"time"

	"github.com/bds421/rho-kit/core/v2/config"
	"github.com/bds421/rho-kit/core/v2/redact"
	"github.com/bds421/rho-kit/infra/storage/s3backend/v2"
	"github.com/bds421/rho-kit/infra/v2/storage"
	"github.com/bds421/rho-kit/infra/v2/storage/encryption"
	"github.com/bds421/rho-kit/infra/v2/storage/localbackend"

	"github.com/data-insights-ai/aiyori/internal/app/limits"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/identity/pictures"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// MaxOpenDownloads bounds the files the api sends at once, so a few slow
// readers cannot hold every connection to the blob store. rho-kit's
// encryption streams, about two 64 KiB segments per open file.
const MaxOpenDownloads = files.DefaultMaxDownloads

// MaxOpenUploads is how many uploads are stored at once: one per CPU, 8
// at least, so a small host still takes a few. chat waits for a slot
// before it reads a body, so uploads queue per account.
var MaxOpenUploads = max(runtime.NumCPU(), 8)

// MaxOpenAvatars is how many avatar files the api reads at once (identity),
// a small PNG each; avatars are processed pictures.DefaultMaxAvatarUploads
// at a time. Both share the blob store, so its bounds are the sums.
const MaxOpenAvatars = pictures.DefaultMaxAvatarDownloads

// Storage is where attachments and avatars go: STORAGE=disk (a directory, in
// Compose a volume) or STORAGE=s3 (a bucket, STORAGE_S3_* as rho-kit's
// s3backend reads them). Either way every file is encrypted with
// STORAGE_ENCRYPTION_KEY before it leaves the api.
type Storage struct {
	kind string
	Dir  string
	s3   s3backend.Config
	// spoolDir is where S3's backend first writes an upload whose size
	// the client did not say (STORAGE_SPOOL_DIR, the system's temporary
	// directory when empty): S3 needs the length before the body.
	spoolDir string
	// key is STORAGE_ENCRYPTION_KEY, nil in the work role, which only
	// deletes files (StorageKeyless).
	Key []byte
	// uploadMaxAge is how long an upload may wait for a message;
	// purgeEvery how often the purge runs.
	uploadMaxAge time.Duration
	purgeEvery   time.Duration
	// transfers are the request deadlines (limits.StackOptions).
	Transfers limits.Transfer
	// Quota is what the files of one account and of the workspace take at
	// most (files.WithQuota): UPLOAD_QUOTA_ACCOUNT_GB and
	// UPLOAD_QUOTA_WORKSPACE_GB, 0 for none.
	Quota files.Option
}

// StorageKeyed and StorageKeyless say whether a role reads and writes
// files, and so holds STORAGE_ENCRYPTION_KEY (the api), or only deletes
// them (the work role's purge).
const (
	StorageKeyed   = true
	StorageKeyless = false
)

// LoadStorage reads the blob store's settings. keyed (StorageKeyed) requires
// STORAGE_ENCRYPTION_KEY, which only a role that reads and writes files
// holds; a role that only deletes files starts without it.
func LoadStorage(keyed bool) (Storage, error) {
	var errs []error
	c := Storage{
		kind:         config.Get("STORAGE", "disk"),
		Dir:          config.Get("STORAGE_DIR", "/var/lib/aiyori/attachments"),
		spoolDir:     config.Get("STORAGE_SPOOL_DIR", ""),
		uploadMaxAge: Duration("UPLOAD_MAX_AGE", 24*time.Hour, &errs),
		purgeEvery:   Duration("UPLOAD_PURGE_INTERVAL", 10*time.Minute, &errs),
		Transfers: limits.Transfer{
			Request:         limits.RequestTimeout,
			Deadline:        limits.TransferTimeout,
			Idle:            Duration("TRANSFER_IDLE_TIMEOUT", 30*time.Second, &errs),
			UploadMinRate:   Rate("UPLOAD_MIN_RATE", 64<<10, &errs),
			DownloadMinRate: Rate("DOWNLOAD_MIN_RATE", 64<<10, &errs),
		},
	}
	c.Quota = files.WithQuota(
		GiB("UPLOAD_QUOTA_ACCOUNT_GB", files.DefaultAccountQuota, &errs), GiB("UPLOAD_QUOTA_WORKSPACE_GB", files.DefaultWorkspaceQuota, &errs))
	if keyed {
		key, err := hex.DecodeString(config.MustGetSecret("STORAGE_ENCRYPTION_KEY", ""))
		if err != nil || len(key) != 32 {
			errs = append(errs, redact.Safe("STORAGE_ENCRYPTION_KEY must be 64 hexadecimal digits (32 bytes, secrets.sh creates it)"))
		}
		c.Key = key
	}
	var err error
	switch c.kind {
	case "disk":
		if c.Dir == "" {
			errs = append(errs, redact.Safe("STORAGE_DIR is required for STORAGE=disk"))
		}
	case "s3":
		c.s3, err = s3backend.LoadConfig("STORAGE", "")
		errs = append(errs, redact.WrapSafe("STORAGE=s3 needs the STORAGE_S3_* settings", err))
	default:
		errs = append(errs, redact.Safef("STORAGE must be disk or s3, got %q", c.kind))
	}
	return c, errors.Join(errs...)
}

// Count reads a positive whole number, fallback when unset.
func Count(name string, fallback int, errs *[]error) int {
	var p config.Parser
	n := p.PositiveInt(name, fallback)
	if err := p.Err(); err != nil {
		*errs = append(*errs, err)
	}
	return n
}

// Duration reads a positive Go duration (90s, 24h), fallback when unset.
func Duration(name string, fallback time.Duration, errs *[]error) time.Duration {
	var env module.Env
	d := env.Duration(name, fallback)
	if err := env.Err(); err != nil {
		*errs = append(*errs, err)
	}
	return d
}

// Rate reads a positive number of bytes per second, fallback when unset.
func Rate(name string, fallback int64, errs *[]error) int64 {
	raw := config.Get(name, "")
	if raw == "" {
		return fallback
	}
	r, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || r <= 0 {
		*errs = append(*errs, redact.Safef("%s must be a positive number of bytes per second such as 65536, got %q", name, raw))
	}
	return r
}

// GiB reads a whole number of gibibytes as bytes, 0 for none, fallback
// (bytes) when unset.
func GiB(name string, fallback int64, errs *[]error) int64 {
	raw := config.Get(name, "")
	if raw == "" {
		return fallback
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 0 || n > 1<<23 {
		*errs = append(*errs, redact.Safef("%s must be a whole number of gibibytes from 0 (none) to 8388608, got %q", name, raw))
		return fallback
	}
	return n << 30
}

// BlobStore builds the configured backend inside rho-kit's encryption
// (AES-256-GCM, each object bound to its key). Presigned URLs would hand
// out ciphertext, so downloads go through the api. Without the key the
// store deletes and lists files and refuses to read or write them.
func (c Storage) BlobStore(ctx context.Context) (storage.Storage, error) {
	var backend storage.Storage
	switch c.kind {
	case "s3":
		b, err := s3backend.NewContext(ctx, c.s3, s3backend.WithSpoolDir(c.spoolDir))
		if err != nil {
			return nil, redact.WrapSafe("S3 storage", err)
		}
		backend = b
	default:
		b, err := localbackend.New(c.Dir)
		if err != nil {
			return nil, redact.WrapSafe("disk storage", err)
		}
		backend = b
	}
	if c.Key == nil {
		return encryption.WithoutKey(backend), nil
	}
	return encryption.New(backend, encryption.StaticKey(c.Key)), nil
}

// Purge removes deleted and forgotten uploads, and on disk the temporary
// files of writes that died, every interval until ctx ends, in the work
// role; several of them may purge at once, as each step is idempotent.
func (c Storage) Purge(logger *slog.Logger, uploads *files.Service) func(context.Context) error {
	return func(ctx context.Context) error { return purgeLoop(ctx, logger, uploads, c) }
}

func purgeLoop(ctx context.Context, logger *slog.Logger, uploads *files.Service, c Storage) error {
	return module.Every(ctx, c.purgeEvery, func(ctx context.Context) {
		removed, err := uploads.PurgeAttachments(ctx, c.uploadMaxAge)
		logRemoved(ctx, logger, "attachments", removed, err)
		removed, err = c.removeStaleTemporaries(ctx)
		logRemoved(ctx, logger, "temporary files", removed, err)
	})
}

// staleTemporaryAge is how long a disk write's temporary file goes
// unwritten before it counts as a crashed write's: a transfer ends after
// TransferTimeout (5 minutes) in any case, so an hour is far above any
// live write.
const staleTemporaryAge = time.Hour

// removeStaleTemporaries removes the temporary files a write on disk left
// when its process died (an import archive of up to IMPORT_MAX_ARCHIVE_MB);
// on S3 an unfinished upload leaves nothing.
func (c Storage) removeStaleTemporaries(ctx context.Context) (int, error) {
	if c.kind != "disk" {
		return 0, nil
	}
	b, err := localbackend.New(c.Dir)
	if err != nil {
		return 0, fmt.Errorf("disk storage: %w", err)
	}
	return b.RemoveStaleTemporaries(ctx, staleTemporaryAge)
}

// logRemoved logs what a cleanup removed, or why it failed while the api
// still runs.
func logRemoved(ctx context.Context, logger *slog.Logger, what string, removed int, err error) {
	switch {
	case err != nil && ctx.Err() == nil:
		logger.LogAttrs(ctx, slog.LevelError, "remove "+what, slog.Any("error", err))
	case removed > 0:
		logger.LogAttrs(ctx, slog.LevelInfo, "removed "+what, slog.Int("count", removed))
	}
}
