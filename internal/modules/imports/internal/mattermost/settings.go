// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mattermost

import (
	"encoding/json/v2"
	"strings"
	"time"
)

// Settings are a person's own settings in Mattermost, as its export
// writes them: strings, "true" and "false" for a switch.
type Settings struct {
	Locale          string     `json:"locale"`
	NotifyProps     UserNotify `json:"notify_props"`
	MilitaryTime    string     `json:"military_time"`
	SendOnCtrlEnter string     `json:"send_on_ctrl_enter"`
	MessageDisplay  string     `json:"message_display"`
	Theme           string     `json:"theme"`
	ProfileImage    string     `json:"profile_image"`
	CustomStatus    *Status    `json:"custom_status"`
}

// UserNotify are a person's notification defaults: when the desktop and
// the phone alert ("all", "mention", "none") and the words that count as
// a mention, separated by commas.
type UserNotify struct {
	Desktop     string `json:"desktop"`
	Mobile      string `json:"mobile"`
	MentionKeys string `json:"mention_keys"`
}

// ChannelNotify is a person's override for one channel or conversation:
// "default" or a level, and mark_unread "mention" for one they muted.
type ChannelNotify struct {
	Desktop    string `json:"desktop"`
	MarkUnread string `json:"mark_unread"`
}

// Muted reports whether the person muted the channel.
func (n ChannelNotify) Muted() bool { return n.MarkUnread == "mention" }

// Level is when a person's notifications alert: the desktop's, else the
// phone's; "" when the export says neither.
func (n UserNotify) Level() string {
	if n.Desktop != "" {
		return n.Desktop
	}
	return n.Mobile
}

// Keywords are the person's own mention keys: Mattermost lists their
// username and @username among them, which mention them anyway.
func (u User) Keywords() []string {
	var out []string
	for k := range strings.SplitSeq(u.NotifyProps.MentionKeys, ",") {
		k = strings.TrimSpace(k)
		if k != "" && !strings.EqualFold(strings.TrimPrefix(k, "@"), u.Username) {
			out = append(out, k)
		}
	}
	return out
}

// Language is the person's locale's language ("de" of "de-AT").
func (s Settings) Language() string {
	lang, _, _ := strings.Cut(strings.ReplaceAll(s.Locale, "_", "-"), "-")
	return strings.ToLower(lang)
}

// DarkTheme reports whether the person's theme is one of Mattermost's
// dark ones (Onyx, Indigo), and ok whether it names one of its themes.
func (s Settings) DarkTheme() (dark, ok bool) {
	var t struct {
		Type string `json:"type"`
	}
	if s.Theme == "" || json.Unmarshal([]byte(s.Theme), &t) != nil {
		return false, false
	}
	switch strings.ToLower(t.Type) {
	case "onyx", "indigo":
		return true, true
	case "denim", "sapphire", "quartz":
		return false, true
	}
	return false, false
}

// image checks a profile image's path, if there is one, after err.
func image(p string, err error) error {
	if err != nil || p == "" {
		return err
	}
	if _, ok := DataPath(p); !ok {
		return want(false, "profile image path")
	}
	return nil
}

// Status is a person's custom status: an emoji by its short code, a
// text, and when it ends (RFC 3339; the zero time or none for never).
type Status struct {
	Emoji     string `json:"emoji"`
	Text      string `json:"text"`
	ExpiresAt string `json:"expires_at"`
}

// Until is when the status ends; nil for never or a time that does not
// parse.
func (s Status) Until() *time.Time {
	t, err := time.Parse(time.RFC3339, s.ExpiresAt)
	if err != nil || t.IsZero() || t.Year() <= 1 {
		return nil
	}
	return &t
}
