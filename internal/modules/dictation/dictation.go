// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package dictation is the dictation module (docs/adr/0018-feature-modules.md):
// how the message field turns speech into text. An admin chooses off,
// the browser's own recognition (the server takes no part) or a
// speech-to-text service the server calls with the recording
// (Transcribe), speaking the OpenAI-compatible transcription request. The
// service's key is sealed and never shown again; neither the audio nor
// the text is kept or logged.
package dictation

import (
	"context"
	"errors"
	"time"
	"uuid"
)

// ModuleName is the module's name: its schema, fragment and settings.
const ModuleName = "dictation"

// EventChanged is the realtime event, on public-channels, that the
// settings changed; composers refetch them.
const EventChanged = "dictation.changed"

// Mode is how dictation works.
type Mode string

// The modes. A new workspace has ModeBrowser: it costs nothing and needs
// no setup, and the browser maker's service gets the audio, which the
// handbook says.
const (
	ModeOff     Mode = "off"
	ModeBrowser Mode = "browser"
	ModeService Mode = "service"
)

// MaxAudio is the largest recording Transcribe takes. The server bounds a
// recording by its size alone: its length would need each container
// parsed. The browser stops a recording after two minutes, which fit
// within this at Safari's AAC bitrate, the highest browsers record at.
const MaxAudio = 4 << 20

// The errors the service returns; the HTTP adapter maps each to a status.
var (
	// ErrNotFound: dictation is not service, so there is nothing to call.
	ErrNotFound = errors.New("dictation: not found")
	// ErrForbidden: the caller may not do this.
	ErrForbidden = errors.New("dictation: not allowed")
	// ErrInvalidInput: a field is malformed; the text names the field.
	ErrInvalidInput = errors.New("dictation: invalid input")
	// ErrTooMany: the caller sent more recordings than the limit allows.
	ErrTooMany = errors.New("dictation: too many recordings")
	// ErrUnavailable: the service did not answer as it should.
	ErrUnavailable = errors.New("dictation: the service did not answer")
)

// Transcriber is a speech-to-text service outside, reached through the
// egress rules (docs/adr/0013-egress.md); internal/openai is one.
// It is given the recording and the language, never who speaks.
type Transcriber interface {
	Transcribe(ctx context.Context, r Request) (string, error)
}

// Request is one recording for the service.
type Request struct {
	BaseURL, Key, Model string
	// Language is ISO 639-1, empty to let the service guess.
	Language string
	Audio    []byte
	Format   Format
}

// Config is what an admin set, the key sealed (Sealer) and bound to the
// base URL.
type Config struct {
	Mode      Mode
	BaseURL   string
	Model     string
	SealedKey []byte
	UpdatedBy uuid.UUID
	UpdatedAt time.Time
}

// Settings is Config as the caller may read it, never with the key:
// everyone the mode and the service's host, so people see where their
// recordings go; an admin also the address, the model and whether a key
// is stored (Full).
type Settings struct {
	Mode Mode
	Host string
	// Full is set for an admin, who gets the fields below.
	Full    bool
	BaseURL string
	Model   string
	KeySet  bool
}

// Change holds the settings to change; nil fields stay.
type Change struct {
	Mode    *Mode
	BaseURL *string
	Model   *string
	Key     *string
}

// Store keeps the one Config; internal/postgres implements it.
type Store interface {
	// Config returns ErrNotFound until an admin saved one.
	Config(ctx context.Context) (Config, error)
	// Save stores c and writes EventChanged with it.
	Save(ctx context.Context, c Config) error
}

// Sealer seals the service's key at rest, bound to its use: rho-kit's
// envelope Box over SECRETS_KEK.
type Sealer interface {
	Seal(ctx context.Context, plain []byte, binding ...string) ([]byte, error)
	Open(ctx context.Context, sealed []byte, binding ...string) ([]byte, error)
}

// Limiter bounds how many recordings an account sends: the api's keyed
// rate limiter (module.Core.LimiterOf).
type Limiter interface {
	Allow(ctx context.Context, key string) (allowed bool, retryAfter time.Duration, err error)
}
