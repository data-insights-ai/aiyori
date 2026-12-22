// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package pictures

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/draw"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// LogoStyle is how a square shows the workspace's logo.
type LogoStyle int

// The styles of the logo on a square. LogoPlain shows the logo on
// transparency as large as it fits, for a place that shows the square as
// it is (a mail, an app icon for any use). LogoMaskable may be cut to any
// shape that holds the central circle of 80 % (the safe zone of the web
// app manifest), so the logo's diagonal stays inside it, on AppGround
// that fills the rest. LogoTile stands on AppGround with a margin of 10 %:
// iOS rounds the corners of an opaque square and shows transparency as
// black.
const (
	LogoPlain LogoStyle = iota
	LogoMaskable
	LogoTile
)

// The sides a square of the logo may have. The stored logo is at most
// logoSide, so a larger square would only be blurred.
const (
	MinLogoSquare = 16
	MaxLogoSquare = logoSide
)

// AppGround is the design system's page ground in light (--di-paper-ground),
// which the manifest names as the app's colors and the maskable and tile
// squares stand on. web/vite/appShell.test.ts holds it to the design system.
const AppGround = "#f4efe3"

// squareRevision changes with the way squares are drawn, so a release
// that draws them differently gives them a new version and URL.
const squareRevision = 1

// LogoSquare is the logo drawn on a square, as a PNG, and the version of
// the logo and drawing it shows: a new logo has a new version.
type LogoSquare struct {
	PNG     []byte
	Version string
}

// squareKey names one drawing of the logo.
type squareKey struct {
	side  int
	style LogoStyle
}

// logoSquares keeps the squares drawn from one version of the logo: each
// is drawn once per process, on first request, and dropped with the logo.
type logoSquares struct {
	mu      sync.Mutex
	version string
	files   map[squareKey][]byte
	// drawing lets one request at a time read and draw the logo, so
	// requests that all miss (a cold start, a new logo) on this public
	// path hold one decoded logo, not one each.
	drawing sync.Mutex
}

// Logo returns the workspace's logo drawn on a square of side pixels in
// style, for everyone, as the sign-in page shows the logo; it is the one
// place a square of the logo is made (the installed app's icons; a mail
// keeps the logo's shape, MailLogo). identity.ErrNotFound when the
// workspace has no logo, identity.ErrInvalidInput for a side outside
// MinLogoSquare and MaxLogoSquare or an unknown style. A square drawn before is answered
// from memory: only the workspace's row is read, not the logo.
func (s *Service) Logo(ctx context.Context, side int, style LogoStyle) (LogoSquare, error) {
	if side < MinLogoSquare || side > MaxLogoSquare || style < LogoPlain || style > LogoTile {
		return LogoSquare{}, fmt.Errorf("%w: logo square %d style %d", identity.ErrInvalidInput, side, style)
	}
	key := squareKey{side: side, style: style}
	w, err := s.core.Workspace(ctx)
	if err != nil {
		return LogoSquare{}, err
	}
	if w.LogoUpdatedAt == nil {
		return LogoSquare{}, identity.ErrNotFound
	}
	if file, ok := s.squares.get(logoVersion(*w.LogoUpdatedAt), key); ok {
		return file, nil
	}
	s.squares.drawing.Lock()
	defer s.squares.drawing.Unlock()
	if file, ok := s.squares.get(logoVersion(*w.LogoUpdatedAt), key); ok {
		return file, nil
	}
	logo, err := s.store.WorkspaceLogo(ctx)
	if err != nil {
		return LogoSquare{}, err
	}
	version := logoVersion(logo.UpdatedAt)
	file, err := drawSquare(logo.PNG, key)
	if err != nil {
		return LogoSquare{}, err
	}
	s.squares.put(version, key, file)
	return LogoSquare{PNG: file, Version: version}, nil
}

func (c *logoSquares) get(version string, key squareKey) (LogoSquare, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	file, ok := c.files[key]
	if !ok || c.version != version {
		return LogoSquare{}, false
	}
	return LogoSquare{PNG: file, Version: version}, true
}

// put keeps file for version, and forgets the squares of another version.
func (c *logoSquares) put(version string, key squareKey, file []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.version != version {
		c.version, c.files = version, map[squareKey][]byte{}
	}
	c.files[key] = file
}

// logoVersion names the squares of the logo stored at updated, drawn by
// this release's squareRevision on AppGround.
func logoVersion(updated time.Time) string {
	sum := sha256.Sum256([]byte(strconv.Itoa(squareRevision) + "|" + AppGround + "|" + strconv.FormatInt(updated.UnixMicro(), 10)))
	return hex.EncodeToString(sum[:8])
}

// drawSquare draws the stored logo, a PNG the service encoded, as key says.
func drawSquare(logoPNG []byte, key squareKey) ([]byte, error) {
	logo, err := png.Decode(bytes.NewReader(logoPNG))
	if err != nil {
		return nil, fmt.Errorf("decode the logo: %w", err)
	}
	canvas := image.NewNRGBA(image.Rect(0, 0, key.side, key.side))
	if key.style != LogoPlain {
		draw.Draw(canvas, canvas.Bounds(), image.NewUniform(appGround), image.Point{}, draw.Src)
	}
	b := logo.Bounds()
	w, h := fitSquare(b.Dx(), b.Dy(), key)
	at := image.Pt((key.side-w)/2, (key.side-h)/2)
	draw.CatmullRom.Scale(canvas, image.Rectangle{Min: at, Max: at.Add(image.Pt(w, h))}, logo, b, draw.Over, nil)
	var out bytes.Buffer
	if err := png.Encode(&out, canvas); err != nil {
		return nil, fmt.Errorf("encode the logo square: %w", err)
	}
	return out.Bytes(), nil
}

// fitSquare is the largest size of a w × h logo on the square, keeping its
// aspect, rounded down so it never passes its bound, and at least a pixel.
func fitSquare(w, h int, key squareKey) (int, int) {
	side := float64(key.side)
	var factor float64
	switch key.style {
	case LogoMaskable:
		// The rectangle's diagonal is the safe circle's diameter.
		factor = 0.8 * side / math.Hypot(float64(w), float64(h))
	case LogoTile:
		factor = 0.8 * side / float64(max(w, h))
	default:
		factor = side / float64(max(w, h))
	}
	return max(1, int(float64(w)*factor)), max(1, int(float64(h)*factor))
}

// appGround is AppGround as a color.
var appGround = func() color.NRGBA {
	v, err := strconv.ParseUint(strings.TrimPrefix(AppGround, "#"), 16, 32)
	if err != nil {
		panic(err)
	}
	return color.NRGBA{R: uint8(v >> 16 & 0xff), G: uint8(v >> 8 & 0xff), B: uint8(v & 0xff), A: 255}
}()
