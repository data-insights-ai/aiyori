// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package gifs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/mentions"

	"github.com/bds421/rho-kit/runtime/v2/concurrency"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Audit records the changes of the settings; the audit log satisfies it.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}

// Ports are what the service works on.
type Ports struct {
	Store Store
	// Providers are the providers this server has, by name.
	Providers map[string]Provider
	Sealer    Sealer
	Audit     Audit
	// Demo refuses what sends a demo visitor's data out (DEMO_MODE):
	// enabling is refused, and search and images answer as while off.
	Demo bool
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// searchLimit is how many results a search shows; slots and
// slotsPerCaller bound the images passed on at once.
const (
	searchLimit    = 24
	slots          = 8
	slotsPerCaller = 2
	maxQuery       = 100
)

// keyBinding ties a sealed key to its use, so it opens nowhere else.
const keyBinding = "aiyori/gif-provider-key"

// gifID is the shape of a provider's id; it goes into a URL path.
var gifID = regexp.MustCompile(`^[A-Za-z0-9]{1,64}$`)

// Service is what the module does; every method acts for the caller in
// the context (identity.PrincipalFrom).
type Service struct {
	p     Ports
	slots *concurrency.KeyedSlots[uuid.UUID]
}

// NewService builds the service.
func NewService(p Ports) *Service {
	if p.Now == nil {
		p.Now = time.Now
	}
	return &Service{p: p, slots: concurrency.NewKeyedSlots[uuid.UUID](slots, slotsPerCaller)}
}

// Settings tells everyone signed in whether GIF search is on.
func (s *Service) Settings(ctx context.Context) (Settings, error) {
	if _, err := identity.PrincipalFrom(ctx); err != nil {
		return Settings{}, err
	}
	c, err := s.config(ctx)
	if err != nil {
		return Settings{}, err
	}
	return settingsOf(c), nil
}

func settingsOf(c Config) Settings {
	return Settings{Enabled: c.Enabled, Provider: c.Provider, KeySet: len(c.SealedKey) > 0}
}

// config is the stored configuration, or a new workspace's: off.
func (s *Service) config(ctx context.Context) (Config, error) {
	c, err := s.p.Store.Config(ctx)
	if errors.Is(err, ErrNotFound) {
		return Config{Provider: DefaultProvider}, nil
	}
	return c, err
}

// Update changes the settings for an admin. A new provider drops the old
// one's key; enabling needs a key and a provider the server has.
func (s *Service) Update(ctx context.Context, ch Change) (Settings, error) {
	if s.p.Demo {
		return Settings{}, fmt.Errorf("%w: GIF search is off on a demo instance", ErrForbidden)
	}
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
	if c.Enabled && (len(c.SealedKey) == 0 || s.p.Providers[c.Provider] == nil) {
		return Settings{}, fmt.Errorf("%w: enabled: needs a provider this server has and its key", ErrInvalidInput)
	}
	c.UpdatedBy, c.UpdatedAt = p.UserID, s.p.Now()
	if err := s.p.Store.Save(ctx, c); err != nil {
		return Settings{}, err
	}
	if s.p.Audit != nil {
		s.p.Audit.Record(ctx, audit.Entry{Action: audit.GifProviderUpdated, Target: "gif-settings", Actor: p.UserID, KeyID: p.KeyID,
			Details: map[string]string{"fields": strings.Join(fields, ",")}})
	}
	return settingsOf(c), nil
}

// apply sets the fields ch names and returns their names; the key is
// sealed here and never kept in the clear.
func (s *Service) apply(ctx context.Context, c *Config, ch Change) ([]string, error) {
	var fields []string
	if ch.Provider != nil && *ch.Provider != c.Provider {
		if s.p.Providers[*ch.Provider] == nil {
			return nil, fmt.Errorf("%w: provider: not one this server has", ErrInvalidInput)
		}
		c.Provider, c.SealedKey = *ch.Provider, nil
		fields = append(fields, "provider")
	}
	if ch.Key != nil {
		key := strings.TrimSpace(*ch.Key)
		if len(key) < 8 || len(key) > 256 {
			return nil, fmt.Errorf("%w: key: 8 to 256 characters", ErrInvalidInput)
		}
		if s.p.Sealer == nil {
			return nil, fmt.Errorf("%w: key: this server cannot store one", ErrInvalidInput)
		}
		sealed, err := s.p.Sealer.Seal(ctx, []byte(key), keyBinding, c.Provider)
		if err != nil {
			return nil, fmt.Errorf("seal the key: %w", err)
		}
		c.SealedKey = sealed
		fields = append(fields, "key")
	}
	if ch.Enabled != nil {
		c.Enabled = *ch.Enabled
		fields = append(fields, "enabled")
	}
	return fields, nil
}

// enabled is the provider while GIF search is on; off, and always on a
// demo instance, everything GIF answers ErrNotFound, so nothing of it
// shows and no search text leaves.
func (s *Service) enabled(ctx context.Context) (Config, Provider, error) {
	if _, err := identity.PrincipalFrom(ctx); err != nil {
		return Config{}, nil, err
	}
	if s.p.Demo {
		return Config{}, nil, ErrNotFound
	}
	c, err := s.config(ctx)
	if err != nil {
		return Config{}, nil, err
	}
	provider := s.p.Providers[c.Provider]
	if !c.Enabled || provider == nil {
		return Config{}, nil, ErrNotFound
	}
	return c, provider, nil
}

// On reports whether GIF search is on, for the /gif command; a failed
// read counts as off.
func (s *Service) On(ctx context.Context) bool {
	_, _, err := s.enabled(ctx)
	return err == nil
}

// Search asks the provider for query, with nothing about the caller.
func (s *Service) Search(ctx context.Context, query string) ([]Gif, error) {
	query = strings.TrimSpace(query)
	if query == "" || utf8.RuneCountInString(query) > maxQuery {
		return nil, fmt.Errorf("%w: q: 1 to %d characters", ErrInvalidInput, maxQuery)
	}
	c, provider, err := s.enabled(ctx)
	if err != nil {
		return nil, err
	}
	key, err := s.p.Sealer.Open(ctx, c.SealedKey, keyBinding, c.Provider)
	if err != nil {
		return nil, fmt.Errorf("open the key: %w", err)
	}
	found, err := provider.Search(ctx, string(key), query, searchLimit)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	// An id goes into the Markdown a pick posts and the image path: one
	// that is not the provider's plain kind is dropped.
	found = slices.DeleteFunc(found, func(g Gif) bool { return !gifID.MatchString(g.ID) })
	for i := range found {
		if found[i].Title = strings.TrimSpace(found[i].Title); found[i].Title == "" {
			found[i].Title = "GIF"
		}
	}
	return found, nil
}

// Image fetches a GIF for a reader through the provider within a slot,
// taken without waiting (ErrBusy when the caller's or all are taken); the
// caller closes it, which frees the slot.
func (s *Service) Image(ctx context.Context, id string, still bool) (File, error) {
	if !gifID.MatchString(id) {
		return File{}, ErrNotFound
	}
	_, provider, err := s.enabled(ctx)
	if err != nil {
		return File{}, err
	}
	p, _ := identity.PrincipalFrom(ctx) // enabled checked it
	release, ok := s.slots.TryAcquire(p.UserID)
	if !ok {
		return File{}, ErrBusy
	}
	f, err := provider.Image(ctx, id, still)
	if err != nil {
		release()
		return File{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	f.Body = &slotted{ReadCloser: f.Body, release: release}
	return f, nil
}

// slotted gives its slot back when closed.
type slotted struct {
	io.ReadCloser
	release func()
}

func (s *slotted) Close() error {
	defer s.release()
	return s.ReadCloser.Close()
}

// Markdown is how a message shows a GIF: an image whose link is the api's
// own (getGifImage), with the title as its alternative text and the size
// as the link's fragment, which never reaches the server and lets readers
// keep the space free before the image loads.
func Markdown(g Gif) string {
	title := strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		return r
	}, g.Title)
	size := ""
	if g.Width > 0 && g.Height > 0 {
		size = "#" + strconv.Itoa(g.Width) + "x" + strconv.Itoa(g.Height)
	}
	return "![" + mentions.Literal(title) + "](/api/v1/gifs/" + g.ID + "/image" + size + ")"
}
