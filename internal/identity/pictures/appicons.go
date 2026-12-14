// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package pictures

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// AppIcon names an icon of the installed app made from the logo.
type AppIcon string

// The icons of the installed app: the manifest's, for any use and
// maskable, and iOS's home-screen icon.
const (
	IconAny192      AppIcon = "icon-192"
	IconAny512      AppIcon = "icon-512"
	IconMaskable192 AppIcon = "maskable-192"
	IconMaskable512 AppIcon = "maskable-512"
	IconAppleTouch  AppIcon = "apple-touch-icon"
)

// appIcons are the squares of the logo each icon is.
var appIcons = map[AppIcon]squareKey{
	IconAny192:      {side: 192, style: LogoPlain},
	IconAny512:      {side: 512, style: LogoPlain},
	IconMaskable192: {side: 192, style: LogoMaskable},
	IconMaskable512: {side: 512, style: LogoMaskable},
	IconAppleTouch:  {side: 180, style: LogoTile},
}

// DefaultAppName is the installed app's name when the workspace has none.
const DefaultAppName = "Aiyori"

// shortNameLength is the most characters a home screen shows of a name
// before it cuts it itself.
const shortNameLength = 12

// AppIdentity is what the installed app shows of the workspace: its name
// and the version of the icons made from its logo, "" without a logo.
type AppIdentity struct {
	Name, ShortName string
	IconVersion     string
}

// AppIdentity is the installed app's name and icons, for everyone, as the
// sign-in page shows the workspace's name and logo.
func (s *Service) AppIdentity(ctx context.Context) (AppIdentity, error) {
	w, err := s.core.Workspace(ctx)
	if err != nil {
		return AppIdentity{}, err
	}
	name := strings.TrimSpace(w.Name)
	if name == "" {
		name = DefaultAppName
	}
	a := AppIdentity{Name: name, ShortName: shortName(name)}
	if w.LogoUpdatedAt != nil {
		a.IconVersion = logoVersion(*w.LogoUpdatedAt)
	}
	return a, nil
}

// AppIcon returns an icon of the installed app, for everyone;
// identity.ErrNotFound when the workspace has no logo, or for a name
// that is none of the icons.
func (s *Service) AppIcon(ctx context.Context, icon AppIcon) (LogoSquare, error) {
	key, ok := appIcons[icon]
	if !ok {
		return LogoSquare{}, identity.ErrNotFound
	}
	return s.Logo(ctx, key.side, key.style)
}

// shortName is name as a home screen shows it: whole if it fits
// shortNameLength, else the words from its start that fit, else its first
// characters with an ellipsis.
func shortName(name string) string {
	if utf8.RuneCountInString(name) <= shortNameLength {
		return name
	}
	short := ""
	for word := range strings.FieldsSeq(name) {
		next := strings.TrimSpace(short + " " + word)
		if utf8.RuneCountInString(next) > shortNameLength {
			break
		}
		short = next
	}
	if short = strings.TrimRight(short, " ,;:-–—&+/|"); short != "" {
		return short
	}
	runes := []rune(name)
	return strings.TrimSpace(string(runes[:shortNameLength-1])) + "…"
}
