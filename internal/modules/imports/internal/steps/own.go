// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package steps

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/imports"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/reactions"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/pictures"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/mattermost"
)

// A person's own settings are brought over once per source: the objects
// of KindSettings record what was, by the person's username, their
// username with "/avatar", and with "/" and a conversation's id. A run
// again sets nothing recorded, so a setting the person changed back to
// its default since, an avatar removed or a status cleared stays so.

// own brings a person's own settings over to their account (Own): their
// preferences, notification defaults and status, and their avatar, each
// only where the account still has the default, so a matched account
// keeps what the person chose in Aiyori.
func (w *worker) own(ctx context.Context, id uuid.UUID, u mattermost.User) error {
	if ok, err := w.isOwnable(ctx, id, u.Username); err != nil || !ok {
		return err
	}
	done, err := w.s.p.Store.Objects(ctx, w.r.Namespace(), imports.KindSettings, []string{u.Username})
	if err != nil {
		return err
	}
	if _, ok := done[u.Username]; !ok {
		if err := w.settings(ctx, id, u); err != nil {
			return err
		}
		if err := w.put(ctx, imports.KindSettings, u.Username, id); err != nil {
			return err
		}
	}
	return w.avatarOnce(ctx, id, u.Username+"/avatar", u.ProfileImage)
}

func (w *worker) settings(ctx context.Context, id uuid.UUID, u mattermost.User) error {
	if err := w.s.p.Own.ImportPreferences(ctx, id, preferencesOf(u.Settings)); err != nil {
		return err
	}
	if err := w.s.p.Own.ImportNotifications(ctx, id, levelOf(u.NotifyProps.Level()), u.Keywords()); err != nil {
		return err
	}
	if u.CustomStatus == nil {
		return nil
	}
	// A status's emoji is a standard one; of a custom one the text stays.
	emoji, _ := reactions.EmojiNamed(u.CustomStatus.Emoji)
	if emoji == "" && u.CustomStatus.Text == "" {
		return nil
	}
	set, err := w.s.p.Own.ImportStatus(ctx, id, emoji, u.CustomStatus.Text, u.CustomStatus.Until())
	if errors.Is(err, chat.ErrInvalidInput) {
		w.problem(imports.SkipInvalid)
		return nil
	}
	if set {
		w.statuses = append(w.statuses, id)
	}
	return err
}

// preferencesOf are the preferences Aiyori has of a person's Mattermost
// settings; a field Mattermost does not set stays empty.
func preferencesOf(s mattermost.Settings) identity.Preferences {
	var p identity.Preferences
	if lang := s.Language(); lang == "en" || lang == "de" || lang == "es" {
		p.Language = lang
	}
	p.TimeFormat = switched(s.MilitaryTime, "h24", "h12")
	p.SendKey = switched(s.SendOnCtrlEnter, "modEnter", "enter")
	switch s.MessageDisplay {
	case "compact":
		p.Density = "compact"
	case "clean":
		p.Density = "comfortable"
	}
	if dark, ok := s.DarkTheme(); ok {
		p.Theme = "light"
		if dark {
			p.Theme = "dark"
		}
	}
	return p
}

// switched is on for "true", off for "false", else empty.
func switched(v, on, off string) string {
	switch v {
	case "true":
		return on
	case "false":
		return off
	}
	return ""
}

// levelOf is Aiyori's level of a Mattermost one ("all", "mention",
// "none"); empty for "default" and anything else.
func levelOf(mm string) string {
	switch mm {
	case "all":
		return "all"
	case "mention":
		return "mentions"
	case "none":
		return "nothing"
	}
	return ""
}

// override is a person's notification override for one conversation.
type override struct {
	userID, channelID uuid.UUID
	username          string
	notify            mattermost.ChannelNotify
}

// overrides brings the people's overrides over where they have none,
// once each.
func (w *worker) overrides(ctx context.Context, list []override) error {
	list, err := w.ownableOnly(ctx, list)
	if err != nil || len(list) == 0 {
		return err
	}
	keys := make([]string, 0, len(list))
	for _, o := range list {
		keys = append(keys, o.username+"/"+o.channelID.String())
	}
	done, err := w.s.p.Store.Objects(ctx, w.r.Namespace(), imports.KindSettings, keys)
	if err != nil {
		return err
	}
	for i, o := range list {
		level, muted := levelOf(o.notify.Desktop), o.notify.Muted()
		if _, ok := done[keys[i]]; ok || level == "" && !muted {
			continue
		}
		if err := w.s.p.Own.ImportConversationNotifications(ctx, o.userID, o.channelID, level, muted); err != nil {
			return err
		}
		if err := w.put(ctx, imports.KindSettings, keys[i], o.userID); err != nil {
			return err
		}
	}
	return nil
}

// avatarOnce makes the profile image an account's avatar while it has
// none, unless key records it was; one missing, too large or no image is
// reported, and a run again tries it again.
func (w *worker) avatarOnce(ctx context.Context, id uuid.UUID, key, path string) error {
	if path == "" {
		return nil
	}
	if done, err := w.s.p.Store.Objects(ctx, w.r.Namespace(), imports.KindSettings, []string{key}); err != nil || len(done) > 0 {
		return err
	}
	taken, err := w.avatar(ctx, id, path)
	if err != nil || !taken {
		return err
	}
	return w.put(ctx, imports.KindSettings, key, id)
}

// avatar gives the account the image with the checks of an upload; false
// when the archive's file cannot be one.
func (w *worker) avatar(ctx context.Context, id uuid.UUID, path string) (bool, error) {
	name, _ := mattermost.DataPath(path) // Decode checked it
	f, ok := w.arc.File(name)
	switch {
	case !ok:
		w.problem(imports.SkipMissingFile)
		return false, nil
	case f.UncompressedSize64 > pictures.MaxAvatarSize:
		w.problem(imports.SkipFileTooLarge)
		return false, nil
	}
	image, err := readAll(f.Open, pictures.MaxAvatarSize)
	if mattermost.Corrupt(err) {
		w.problem(imports.SkipMissingFile)
		return false, nil
	}
	if err != nil {
		return false, err
	}
	err = w.s.p.Own.ImportAvatar(ctx, id, w.s.p.Detect(image), image)
	if errors.Is(err, identity.ErrInvalidInput) || errors.Is(err, identity.ErrTooLarge) {
		w.problem(imports.SkipInvalid)
		return false, nil
	}
	return err == nil, err
}

// announce tells the watchers of those this step set a status for,
// whatever else came of it: they are stored.
func (w *worker) announce(ctx context.Context, err error) error {
	if len(w.statuses) == 0 {
		return err
	}
	return errors.Join(err, w.s.p.Own.StatusesImported(ctx, w.statuses))
}
