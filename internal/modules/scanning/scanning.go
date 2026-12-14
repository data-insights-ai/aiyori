// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package scanning is the scanning module (docs/adr/0018-feature-modules.md):
// whether uploads go to a malware scanner an admin runs or buys, which it
// reaches over ICAP (RFC 3507) through the egress rules. The module holds
// the settings and speaks to the scanner; chat's files keep the state of
// each file and its queue (files.Scanner, the core port it implements).
package scanning

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/files"
)

// ModuleName is the module's name: its schema, fragment and settings.
const ModuleName = "scanning"

// EventChanged is the realtime event, on public-channels, that the
// settings changed; whoever shows them refetches.
const EventChanged = "scanning.changed"

// Mode is whether uploads are scanned.
type Mode string

// The modes. A new workspace has ModeOff: a scanner is the admin's to
// run or buy.
const (
	ModeOff  Mode = "off"
	ModeICAP Mode = "icap"
)

// OverLimit is what happens to an upload larger than the scanner checks.
type OverLimit string

// The choices. A new workspace stores such a file, marked unchecked, as
// Google Drive does: refusing would turn away large files the upload
// limit allows.
const (
	OverLimitStore  OverLimit = "store"
	OverLimitRefuse OverLimit = "refuse"
)

// Unreachable is what happens to a file the scanner cannot check.
type Unreachable string

// The choices. A new workspace holds such a file until it is checked: a
// scanner that is down must not let files through unnoticed.
const (
	UnreachableHold    Unreachable = "hold"
	UnreachableRelease Unreachable = "release"
)

// The bounds of the settings, and a new workspace's.
const (
	MinMaxSize          int64 = 1 << 20
	MaxMaxSize          int64 = 1 << 30
	DefaultMaxSize      int64 = 100 << 20
	MinReleaseAfter           = 5 * time.Minute
	MaxReleaseAfter           = 7 * 24 * time.Hour
	DefaultReleaseAfter       = time.Hour
	// The files stored before scanning was on (files.ScanPolicy
	// .BackfillPerMinute): a pace an ICAP ClamAV checks beside new uploads.
	MinBackfillPerMinute     = 1
	MaxBackfillPerMinute     = 600
	DefaultBackfillPerMinute = 60
)

// The errors the service returns; the HTTP adapter maps each to a status.
var (
	// ErrNotFound: no settings are stored yet.
	ErrNotFound = errors.New("scanning: not found")
	// ErrForbidden: the caller may not do this.
	ErrForbidden = errors.New("scanning: not allowed")
	// ErrInvalidInput: a field is malformed; the text names the field.
	ErrInvalidInput = errors.New("scanning: invalid input")
	// ErrUnavailable: the scanner could not check a file, or scanning is
	// switched off; chat's files try the file again.
	ErrUnavailable = errors.New("scanning: the scanner could not check the file")
)

// Scanner is the malware scanner outside, reached through the egress
// rules (docs/adr/0013-egress.md); internal/icap is one. It gets the
// file's bytes, name and type, never who uploaded it or where.
type Scanner interface {
	Scan(ctx context.Context, url string, f files.ScanFile) (files.Verdict, error)
}

// Config is what an admin set.
type Config struct {
	Mode         Mode
	URL          string
	MaxSize      int64
	OverLimit    OverLimit
	Unreachable  Unreachable
	ReleaseAfter time.Duration
	// BackfillPerMinute is how many files stored without a scan are
	// checked a minute at most, after the new uploads.
	BackfillPerMinute int
	UpdatedBy         uuid.UUID
	UpdatedAt         time.Time
}

// Defaults is a new workspace's configuration.
func Defaults() Config {
	return Config{
		Mode: ModeOff, MaxSize: DefaultMaxSize, OverLimit: OverLimitStore, Unreachable: UnreachableHold, ReleaseAfter: DefaultReleaseAfter,
		BackfillPerMinute: DefaultBackfillPerMinute,
	}
}

// Settings is Config as the caller may read it: everyone where files go
// and which are checked; an admin also the address and what happens
// while the scanner cannot be reached (Full).
type Settings struct {
	Mode      Mode
	Host      string
	MaxSize   int64
	OverLimit OverLimit
	// Full is set for an admin, who gets the fields below.
	Full              bool
	URL               string
	Unreachable       Unreachable
	ReleaseAfter      time.Duration
	BackfillPerMinute int
	// BackfillWaiting is how many stored files still wait for their first
	// check (files.Service.BackfillWaiting).
	BackfillWaiting int
}

// Change holds the settings to change; nil fields stay.
type Change struct {
	Mode              *Mode
	URL               *string
	MaxSize           *int64
	OverLimit         *OverLimit
	Unreachable       *Unreachable
	ReleaseAfter      *time.Duration
	BackfillPerMinute *int
}

// Progress is how far the check of the files stored without one has
// come; chat's files answer it.
type Progress interface {
	BackfillWaiting(ctx context.Context) (int, error)
}

// Pacer paces the check of stored files; rho-kit's ratelimit.Limiter
// implements it.
type Pacer interface {
	Allow(ctx context.Context, key string) (allowed bool, retryAfter time.Duration, err error)
}

// People names the admins, who hear of stored files the scanner blocked;
// identity answers it.
type People interface {
	AdminIDs(ctx context.Context) ([]uuid.UUID, error)
}

// Store keeps the one Config; internal/postgres implements it.
type Store interface {
	// Config returns ErrNotFound until an admin saved one.
	Config(ctx context.Context) (Config, error)
	// Save stores c and writes EventChanged with it.
	Save(ctx context.Context, c Config) error
}
