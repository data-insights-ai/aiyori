// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package mattermost reads a Mattermost bulk export (mmctl export
// create, version 1): the zip, kept as one object in the blob store and
// checked as untrusted input, and its JSONL file, one JSON object per line, each a
// version, team, channel, user, bot, post, direct channel, direct post or
// emoji. Every line is untrusted: Decode checks a line whole, its replies,
// reactions and attachments included, before anything of it is used, so
// a line is taken or skipped, never half.
package mattermost

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// The line types the import reads. Others (role, scheme) are known and
// carry nothing Aiyori keeps.
const (
	TypeVersion       = "version"
	TypeTeam          = "team"
	TypeChannel       = "channel"
	TypeUser          = "user"
	TypeBot           = "bot"
	TypePost          = "post"
	TypeDirectChannel = "direct_channel"
	TypeDirectPost    = "direct_post"
	TypeEmoji         = "emoji"
	typeRole          = "role"
	typeScheme        = "scheme"
)

// Bounds of what one line may hold. Mattermost's own limits are lower
// (16383 characters a message, 8 people in a group message), so a line
// beyond them was not made by Mattermost.
const (
	MaxMessage     = 40000
	MaxReplies     = 10000
	MaxReactions   = 1000
	MaxAttachments = 10
	MaxMembers     = 8
	maxName        = 64
	maxText        = 1024
	maxList        = 10000
)

// Errors of a line. ErrMalformed is a line that is no JSON object;
// ErrUnknownType one of a type the format does not have; ErrInvalid one
// whose fields break the format.
var (
	ErrMalformed   = errors.New("mattermost: malformed line")
	ErrUnknownType = errors.New("mattermost: unknown line type")
	ErrInvalid     = errors.New("mattermost: invalid line")
)

// Line is one decoded line: Type and the one field it names.
type Line struct {
	Type          string         `json:"type"`
	Version       *int           `json:"version,omitempty"`
	Team          *Team          `json:"team,omitempty"`
	Channel       *Channel       `json:"channel,omitempty"`
	User          *User          `json:"user,omitempty"`
	Bot           *Bot           `json:"bot,omitempty"`
	Post          *Post          `json:"post,omitempty"`
	DirectChannel *DirectChannel `json:"direct_channel,omitempty"`
	DirectPost    *DirectPost    `json:"direct_post,omitempty"`
	Emoji         *Emoji         `json:"emoji,omitempty"`
}

// Team is a team; one of them becomes the organization.
type Team struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
}

// Channel is a public (O) or private (P) channel of a team.
type Channel struct {
	Team        string `json:"team"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	Type        string `json:"type"`
	Header      string `json:"header"`
	Purpose     string `json:"purpose"`
	DeletedAt   int64  `json:"deleted_at"`
}

// Private reports whether the channel is private.
func (c Channel) Private() bool { return c.Type == "P" }

// User is a person with the teams and channels they are in.
type User struct {
	Username  string     `json:"username"`
	Email     string     `json:"email"`
	Nickname  string     `json:"nickname"`
	FirstName string     `json:"first_name"`
	LastName  string     `json:"last_name"`
	DeleteAt  int64      `json:"delete_at"`
	Teams     []UserTeam `json:"teams"`
	Settings  `json:",inline"`
}

// DisplayName is the person's name as Mattermost shows it: first and
// last name, else the nickname, else the username.
func (u User) DisplayName() string {
	if name := strings.TrimSpace(u.FirstName + " " + u.LastName); name != "" {
		return name
	}
	if n := strings.TrimSpace(u.Nickname); n != "" {
		return n
	}
	return u.Username
}

// UserTeam is a person's membership of a team and its channels.
type UserTeam struct {
	Name     string        `json:"name"`
	Channels []UserChannel `json:"channels"`
}

// UserChannel is a person's membership of a channel; channel_admin in
// its roles makes them an owner.
type UserChannel struct {
	Name        string        `json:"name"`
	Roles       string        `json:"roles"`
	Favorite    bool          `json:"favorite"`
	NotifyProps ChannelNotify `json:"notify_props"`
}

// Admin reports whether the person administers the channel.
func (c UserChannel) Admin() bool { return slices.Contains(strings.Fields(c.Roles), "channel_admin") }

// Bot is a bot account; it is brought in only where an admin confirms it.
type Bot struct {
	Username     string `json:"username"`
	DisplayName  string `json:"display_name"`
	ProfileImage string `json:"profile_image"`
}

// DirectChannel is a direct or group conversation by its members:
// participants since Mattermost 9, members before, as its own import
// reads them. A conversation with oneself names its member twice.
type DirectChannel struct {
	Participants []Participant `json:"participants"`
	Members      []string      `json:"members"`
	FavoritedBy  []string      `json:"favorited_by"`
}

func (d DirectChannel) check() error {
	if err := members(d.Usernames()); err != nil {
		return err
	}
	if err := want(len(d.FavoritedBy) <= MaxMembers, "favorited_by"); err != nil {
		return err
	}
	return names(d.FavoritedBy...)
}

// Participant is a member of a direct or group conversation.
type Participant struct {
	Username    string        `json:"username"`
	NotifyProps ChannelNotify `json:"notify_props"`
}

// Usernames are the conversation's members.
func (d DirectChannel) Usernames() []string {
	if d.Participants == nil {
		return d.Members
	}
	out := make([]string, len(d.Participants))
	for i, p := range d.Participants {
		out[i] = p.Username
	}
	return out
}

// Emoji is a custom emoji.
type Emoji struct {
	Name  string `json:"name"`
	Image string `json:"image"`
}

// Decode reads and checks one line.
func Decode(raw []byte) (Line, error) {
	var l Line
	if err := json.Unmarshal(raw, &l); err != nil {
		return Line{}, fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	return l, l.check()
}

func (l Line) check() error {
	switch l.Type {
	case TypeVersion:
		return want(l.Version != nil, "version")
	case TypeTeam:
		return need(l.Team != nil, func() error { return l.Team.check() })
	case TypeChannel:
		return need(l.Channel != nil, func() error { return l.Channel.check() })
	case TypeUser:
		return need(l.User != nil, func() error { return l.User.check() })
	case TypeBot:
		return need(l.Bot != nil, func() error { return image(l.Bot.ProfileImage, names(l.Bot.Username)) })
	case TypePost:
		return need(l.Post != nil, func() error { return l.Post.check() })
	case TypeDirectChannel:
		return need(l.DirectChannel != nil, func() error { return l.DirectChannel.check() })
	case TypeDirectPost:
		return need(l.DirectPost != nil, func() error { return l.DirectPost.check() })
	case TypeEmoji:
		return need(l.Emoji != nil, func() error { return l.Emoji.check() })
	case typeRole, typeScheme:
		return nil
	}
	return ErrUnknownType
}

func need(present bool, check func() error) error {
	if !present {
		return fmt.Errorf("%w: the field of its type is missing", ErrInvalid)
	}
	return check()
}

func want(ok bool, field string) error {
	if !ok {
		return fmt.Errorf("%w: %s", ErrInvalid, field)
	}
	return nil
}

func (t Team) check() error { return names(t.Name) }

func (e Emoji) check() error {
	if _, ok := DataPath(e.Image); !ok {
		return fmt.Errorf("%w: emoji image path", ErrInvalid)
	}
	return names(e.Name)
}

func (c Channel) check() error {
	if err := names(c.Team, c.Name); err != nil {
		return err
	}
	return want(c.Type == "O" || c.Type == "P", "channel type")
}

func (u User) check() error {
	if err := names(u.Username); err != nil {
		return err
	}
	if err := image(u.ProfileImage, nil); err != nil {
		return err
	}
	if err := want(u.Email != "" && len(u.Email) <= 254, "email"); err != nil {
		return err
	}
	if err := want(len(u.Teams) <= maxList, "teams"); err != nil {
		return err
	}
	for _, t := range u.Teams {
		if err := names(t.Name); err != nil {
			return err
		}
		if err := want(len(t.Channels) <= maxList, "channels"); err != nil {
			return err
		}
		for _, c := range t.Channels {
			if err := names(c.Name); err != nil {
				return err
			}
		}
	}
	return nil
}

func members(m []string) error {
	if err := want(len(m) >= 1 && len(m) <= MaxMembers, "members"); err != nil {
		return err
	}
	return names(m...)
}

// names checks that each is a name Mattermost could have made: present,
// short, without control characters.
func names(ns ...string) error {
	for _, n := range ns {
		if n == "" || len(n) > maxName || !utf8.ValidString(n) || strings.ContainsFunc(n, isControl) {
			return fmt.Errorf("%w: a name", ErrInvalid)
		}
	}
	return nil
}

func isControl(r rune) bool { return r < 0x20 || r == 0x7f }
