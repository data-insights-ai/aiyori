// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package dictation

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Audit records the changes of the settings; the audit log satisfies it.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}

// Ports are what the service works on.
type Ports struct {
	Store       Store
	Transcriber Transcriber
	Sealer      Sealer
	// Recordings bounds the recordings each account sends; nil is
	// unlimited (tests).
	Recordings Limiter
	Audit      Audit
	// Logger gets one line per recording: its size, format, the time the
	// service took and the outcome, never the audio or the text.
	Logger *slog.Logger
	// Demo refuses what sends a demo visitor's recording out (DEMO_MODE):
	// service cannot be chosen, and Transcribe answers as while off.
	Demo bool
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// keyBinding ties a sealed key to its use and, with the base URL, to the
// service it was given for: a new address never gets the old key.
const keyBinding = "aiyori/dictation-service-key"

// Bounds of the settings' fields.
const (
	maxBaseURL = 500
	maxModel   = 100
	maxKey     = 500
)

// language is the shape of an ISO 639-1 code.
var language = regexp.MustCompile(`^[a-z]{2}$`)

// Service is what the module does; every method acts for the caller in
// the context (identity.PrincipalFrom).
type Service struct{ p Ports }

// NewService builds the service.
func NewService(p Ports) *Service {
	if p.Now == nil {
		p.Now = time.Now
	}
	if p.Logger == nil {
		p.Logger = slog.New(slog.DiscardHandler)
	}
	return &Service{p: p}
}

// Settings tells everyone signed in how dictation works and to which
// host a recording goes; an admin gets the whole configuration but the
// key. A path of the address or the model is the admins' to know.
func (s *Service) Settings(ctx context.Context) (Settings, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Settings{}, err
	}
	c, err := s.config(ctx)
	if err != nil {
		return Settings{}, err
	}
	if !p.ActsAsAdmin() {
		return Settings{Mode: c.Mode, Host: hostOf(c.BaseURL)}, nil
	}
	return settingsOf(c), nil
}

func settingsOf(c Config) Settings {
	return Settings{Mode: c.Mode, Host: hostOf(c.BaseURL), Full: true, BaseURL: c.BaseURL, Model: c.Model, KeySet: len(c.SealedKey) > 0}
}

// hostOf is the host name of a stored address, empty without one.
func hostOf(base string) string {
	u, err := url.Parse(base)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// config is the stored configuration, or a new workspace's: the browser's.
func (s *Service) config(ctx context.Context) (Config, error) {
	c, err := s.p.Store.Config(ctx)
	if errors.Is(err, ErrNotFound) {
		return Config{Mode: ModeBrowser}, nil
	}
	return c, err
}

// Update changes the settings for an admin. service needs an address and
// a model; the key is optional, as a service of one's own may need none.
func (s *Service) Update(ctx context.Context, ch Change) (Settings, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Settings{}, err
	}
	if !p.ActsAsAdmin() {
		return Settings{}, ErrForbidden
	}
	c, err := s.config(ctx)
	if err != nil {
		return Settings{}, err
	}
	fields, err := s.apply(ctx, &c, ch)
	if err != nil {
		return Settings{}, err
	}
	if c.Mode == ModeService {
		if s.p.Demo {
			return Settings{}, fmt.Errorf("%w: a demo instance sends no recording out", ErrForbidden)
		}
		if c.BaseURL == "" || c.Model == "" {
			return Settings{}, fmt.Errorf("%w: mode: service needs a baseUrl and a model", ErrInvalidInput)
		}
	}
	c.UpdatedBy, c.UpdatedAt = p.UserID, s.p.Now()
	if err := s.p.Store.Save(ctx, c); err != nil {
		return Settings{}, err
	}
	if s.p.Audit != nil {
		s.p.Audit.Record(ctx, audit.Entry{Action: audit.DictationSettingsUpdated, Target: "dictation-settings", Actor: p.UserID, KeyID: p.KeyID,
			Details: map[string]string{"fields": strings.Join(fields, ",")}})
	}
	return settingsOf(c), nil
}

// apply sets the fields ch names and returns their names. The address
// comes first, as a new one drops the key sealed for the old; the key is
// sealed here and never kept in the clear.
func (s *Service) apply(ctx context.Context, c *Config, ch Change) ([]string, error) {
	var fields []string
	if ch.BaseURL != nil {
		base, err := baseURL(*ch.BaseURL)
		if err != nil {
			return nil, err
		}
		if base != c.BaseURL {
			c.BaseURL, c.SealedKey = base, nil
			fields = append(fields, "baseUrl")
		}
	}
	if ch.Model != nil {
		model := strings.TrimSpace(*ch.Model)
		if utf8.RuneCountInString(model) > maxModel || strings.ContainsFunc(model, isControl) {
			return nil, fmt.Errorf("%w: model: at most %d characters, one line", ErrInvalidInput, maxModel)
		}
		c.Model = model
		fields = append(fields, "model")
	}
	if ch.Key != nil {
		sealed, err := s.seal(ctx, strings.TrimSpace(*ch.Key), c.BaseURL)
		if err != nil {
			return nil, err
		}
		c.SealedKey = sealed
		fields = append(fields, "key")
	}
	if ch.Mode != nil {
		switch *ch.Mode {
		case ModeOff, ModeBrowser, ModeService:
		default:
			return nil, fmt.Errorf("%w: mode: off, browser or service", ErrInvalidInput)
		}
		c.Mode = *ch.Mode
		fields = append(fields, "mode")
	}
	return fields, nil
}

// seal seals key for base; an empty key removes it.
func (s *Service) seal(ctx context.Context, key, base string) ([]byte, error) {
	if key == "" {
		return nil, nil
	}
	if len(key) > maxKey || strings.ContainsFunc(key, isControl) {
		return nil, fmt.Errorf("%w: key: at most %d characters, one line", ErrInvalidInput, maxKey)
	}
	if base == "" {
		return nil, fmt.Errorf("%w: key: needs a baseUrl to be bound to", ErrInvalidInput)
	}
	if s.p.Sealer == nil {
		return nil, fmt.Errorf("%w: key: this server cannot store one", ErrInvalidInput)
	}
	sealed, err := s.p.Sealer.Seal(ctx, []byte(key), keyBinding, base)
	if err != nil {
		return nil, fmt.Errorf("seal the key: %w", err)
	}
	return sealed, nil
}

// baseURL checks an address of the service: http or https with a host,
// no user, query or fragment, kept without its trailing slash. Whether it
// may be reached is the egress guard's to say when it is called
// (docs/adr/0013-egress.md): http only to a host the admins listed.
func baseURL(raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || len(raw) > maxBaseURL || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", fmt.Errorf("%w: baseUrl: an http or https address without user, query or fragment", ErrInvalidInput)
	}
	return raw, nil
}

func isControl(r rune) bool { return r < 0x20 || r == 0x7F }

// Transcribe sends a recording to the service and returns its text,
// trimmed. The audio's container is detected from its bytes, and its
// length is bounded by its size (MaxAudio); nothing of the recording or
// the text is kept or logged. Guests may not: the organization pays the
// service, and they dictate in the browser alone.
func (s *Service) Transcribe(ctx context.Context, audio []byte, lang string) (string, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return "", err
	}
	if p.Guest() {
		return "", fmt.Errorf("%w: guests dictate in the browser only", ErrForbidden)
	}
	if lang != "" && !language.MatchString(lang) {
		return "", fmt.Errorf("%w: language: ISO 639-1, such as en", ErrInvalidInput)
	}
	if len(audio) == 0 || len(audio) > MaxAudio {
		return "", fmt.Errorf("%w: body: a recording of 1 byte to %d MiB", ErrInvalidInput, MaxAudio>>20)
	}
	format, ok := formatOf(audio)
	if !ok {
		return "", fmt.Errorf("%w: body: a recording in WebM, Ogg, MP4, WAV, MP3 or FLAC", ErrInvalidInput)
	}
	c, err := s.config(ctx)
	if err != nil {
		return "", err
	}
	if s.p.Demo || c.Mode != ModeService || s.p.Transcriber == nil {
		return "", ErrNotFound
	}
	if err := s.allow(ctx, p); err != nil {
		return "", err
	}
	key, err := s.key(ctx, c)
	if err != nil {
		return "", err
	}
	start := s.p.Now()
	text, err := s.p.Transcriber.Transcribe(ctx, Request{BaseURL: c.BaseURL, Key: key, Model: c.Model, Language: lang, Audio: audio, Format: format})
	took := s.p.Now().Sub(start)
	if err != nil {
		s.p.Logger.WarnContext(ctx, "dictation: the service failed", slog.Int("bytes", len(audio)), slog.String("format", format.Ext),
			slog.Duration("took", took), slog.Any("error", err))
		return "", fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	s.p.Logger.InfoContext(ctx, "dictation: transcribed", slog.Int("bytes", len(audio)), slog.String("format", format.Ext), slog.Duration("took", took))
	return strings.TrimSpace(text), nil
}

// allow counts a recording against the account's limit.
func (s *Service) allow(ctx context.Context, p identity.Principal) error {
	if s.p.Recordings == nil {
		return nil
	}
	ok, _, err := s.p.Recordings.Allow(ctx, p.UserID.String())
	if err != nil {
		return fmt.Errorf("rate limit: %w", err)
	}
	if !ok {
		return ErrTooMany
	}
	return nil
}

// key opens the stored key for the service it was sealed for; none when
// none is stored.
func (s *Service) key(ctx context.Context, c Config) (string, error) {
	if len(c.SealedKey) == 0 {
		return "", nil
	}
	key, err := s.p.Sealer.Open(ctx, c.SealedKey, keyBinding, c.BaseURL)
	if err != nil {
		return "", fmt.Errorf("open the key: %w", err)
	}
	return string(key), nil
}
