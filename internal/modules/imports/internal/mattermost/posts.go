// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mattermost

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Reaction is one person's emoji on a post, by Mattermost's name.
type Reaction struct {
	User      string `json:"user"`
	EmojiName string `json:"emoji_name"`
	CreateAt  int64  `json:"create_at"`
}

// Attachment names a file of the archive, relative to DataDir.
type Attachment struct {
	Path string `json:"path"`
}

// Reply is a post in a thread.
type Reply struct {
	User             string            `json:"user"`
	Type             string            `json:"type"`
	Message          string            `json:"message"`
	CreateAt         int64             `json:"create_at"`
	EditAt           int64             `json:"edit_at"`
	FlaggedBy        []string          `json:"flagged_by"`
	Reactions        []Reaction        `json:"reactions"`
	Attachments      []Attachment      `json:"attachments"`
	IsPinned         bool              `json:"is_pinned"`
	Props            Props             `json:"props"`
	Metadata         *Metadata         `json:"metadata"`
	Acknowledgements []Acknowledgement `json:"acknowledgements"`
}

// Post is a post in a channel, with its thread.
type Post struct {
	Team            string `json:"team"`
	Channel         string `json:"channel"`
	Reply           `json:",inline"`
	Replies         []Reply          `json:"replies"`
	ThreadFollowers []ThreadFollower `json:"thread_followers"`
}

// ThreadFollower is a person who follows a post's thread.
type ThreadFollower struct {
	User string `json:"user"`
}

// Followers are the usernames of a thread's followers.
func Followers(fs []ThreadFollower) []string {
	out := make([]string, len(fs))
	for i, f := range fs {
		out[i] = f.User
	}
	return out
}

// DirectPost is a post in a direct or group conversation.
type DirectPost struct {
	ChannelMembers  []string `json:"channel_members"`
	Reply           `json:",inline"`
	Replies         []Reply          `json:"replies"`
	ThreadFollowers []ThreadFollower `json:"thread_followers"`
}

func (p Post) check() error {
	if err := names(p.Team, p.Channel); err != nil {
		return err
	}
	if err := thread(p.Reply, p.Replies); err != nil {
		return err
	}
	return followers(p.ThreadFollowers)
}

func (p DirectPost) check() error {
	if err := members(p.ChannelMembers); err != nil {
		return err
	}
	if err := thread(p.Reply, p.Replies); err != nil {
		return err
	}
	return followers(p.ThreadFollowers)
}

func followers(fs []ThreadFollower) error {
	if err := want(len(fs) <= maxList, "thread_followers"); err != nil {
		return err
	}
	return names(Followers(fs)...)
}

func thread(root Reply, replies []Reply) error {
	if err := want(len(replies) <= MaxReplies, "replies"); err != nil {
		return err
	}
	if err := root.check(); err != nil {
		return err
	}
	for _, r := range replies {
		if err := r.check(); err != nil {
			return err
		}
	}
	return nil
}

func (r Reply) check() error {
	if err := names(r.User); err != nil {
		return err
	}
	if err := want(r.CreateAt > 0 && r.EditAt >= 0, "create_at"); err != nil {
		return err
	}
	if err := want(utf8.RuneCountInString(r.Message) <= MaxMessage, "message"); err != nil {
		return err
	}
	if err := want(r.listsFit(), "lists"); err != nil {
		return err
	}
	for _, re := range r.Reactions {
		if err := names(re.User, re.EmojiName); err != nil {
			return err
		}
	}
	if err := names(r.acknowledgers()...); err != nil {
		return err
	}
	for _, a := range r.Attachments {
		if _, ok := DataPath(a.Path); !ok {
			return fmt.Errorf("%w: attachment path", ErrInvalid)
		}
	}
	return names(r.FlaggedBy...)
}

// System reports whether a post is one of Mattermost's system messages
// (someone joined, a header changed), which carry nothing to import.
func (r Reply) System() bool { return strings.HasPrefix(r.Type, "system_") }

// Usernames are everyone a thread names: authors, reactions,
// acknowledgements and flags.
func Usernames(root Reply, replies []Reply) []string {
	var out []string
	for _, p := range append([]Reply{root}, replies...) {
		out = append(out, p.User)
		out = append(out, p.FlaggedBy...)
		for _, r := range p.Reactions {
			out = append(out, r.User)
		}
		out = append(out, p.acknowledgers()...)
	}
	return out
}

// listsFit reports whether a post's lists stay within what one post may
// carry.
func (r Reply) listsFit() bool {
	return len(r.Reactions) <= MaxReactions && len(r.Attachments) <= MaxAttachments &&
		len(r.FlaggedBy) <= maxList && len(r.Acknowledgements) <= MaxReactions
}
