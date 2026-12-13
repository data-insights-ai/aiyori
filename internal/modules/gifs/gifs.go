// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package gifs is the GIF search module (docs/adr/0018-feature-modules.md):
// off until an admin enables a provider the server has with its key,
// which is sealed and never shown again. A search sends the provider the
// key, the text and a limit, nothing about who asks; a GIF is posted as an
// image of the api's own (Markdown), which readers load through Image
// from the provider's media host (docs/adr/0013-egress.md).
package gifs

import (
	"context"
	"errors"
	"io"
	"time"
	"uuid"
)

// ModuleName is the module's name: its schema, fragment and settings.
const ModuleName = "gifs"

// EventChanged is the realtime event, on public-channels, that the
// settings changed; composers refetch them and their menus.
const EventChanged = "gifs.changed"

// DefaultProvider is the provider a new workspace names; nothing is
// called until an admin enables it with a key.
const DefaultProvider = "giphy"

// The errors the service returns; the HTTP adapter maps each to a status.
var (
	// ErrNotFound: GIF search is off, or no such GIF.
	ErrNotFound = errors.New("gifs: not found")
	// ErrForbidden: the caller may not do this.
	ErrForbidden = errors.New("gifs: not allowed")
	// ErrInvalidInput: a field is malformed; the text names the field.
	ErrInvalidInput = errors.New("gifs: invalid input")
	// ErrUnavailable: the provider did not answer as it should.
	ErrUnavailable = errors.New("gifs: the provider did not answer")
	// ErrBusy: the caller, or everyone, has as many images on their way
	// as the slots allow; the browser asks again.
	ErrBusy = errors.New("gifs: too many images at once")
)

// Provider is a GIF search service outside, reached through the egress
// rules (ADR 0013); internal/giphy is one. It is given the search text
// and the key, never who asks.
type Provider interface {
	// Search returns up to limit GIFs for query, the best first.
	Search(ctx context.Context, key, query string, limit int) ([]Gif, error)
	// Image fetches a GIF, or its first frame, from the provider's own
	// media host; the caller closes its body.
	Image(ctx context.Context, id string, still bool) (File, error)
}

// Gif is one search result.
type Gif struct {
	ID            string
	Title         string
	Width, Height int
}

// File is a GIF a provider passes on: its body and its length, 0 when
// the provider did not send one.
type File struct {
	Body   io.ReadCloser
	Length int64
}

// Config is what an admin set: whether search is on, the provider and its
// key, sealed (Sealer).
type Config struct {
	Enabled   bool
	Provider  string
	SealedKey []byte
	UpdatedBy uuid.UUID
	UpdatedAt time.Time
}

// Settings is Config as everyone may read it, without the key.
type Settings struct {
	Enabled  bool
	Provider string
	KeySet   bool
}

// Change holds the settings to change; nil fields stay.
type Change struct {
	Enabled  *bool
	Provider *string
	Key      *string
}

// Store keeps the one Config; internal/postgres implements it.
type Store interface {
	// Config returns ErrNotFound until an admin saved one.
	Config(ctx context.Context) (Config, error)
	// Save stores c and writes EventChanged with it.
	Save(ctx context.Context, c Config) error
}

// Sealer seals the provider's key at rest, bound to its use: rho-kit's
// envelope Box over SECRETS_KEK.
type Sealer interface {
	Seal(ctx context.Context, plain []byte, binding ...string) ([]byte, error)
	Open(ctx context.Context, sealed []byte, binding ...string) ([]byte, error)
}
