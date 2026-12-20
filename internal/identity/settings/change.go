// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package settings

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// maxWindowMinutes is a year, the longest edit or delete window;
// minUploadSize (1 MiB) the smallest upload limit, as limits are shown in
// MiB; maxNotifyAllMembers the largest channel size the rule may name.
const (
	maxWindowMinutes    = 525600
	minUploadSize       = 1 << 20
	maxNotifyAllMembers = 100000
)

// Change holds the settings to change; nil fields stay.
type Change struct {
	Name, DefaultLanguage, TimeZone             *string
	ChannelCreation, GroupCreation, Invitations *identity.Who
	EmojiCreation, ServiceAccountCreation       *identity.Who
	EditWindowMinutes, DeleteWindowMinutes      *int
	NotifyAllMembers                            *int
	MaxUploadSize                               *int64
	MaxAttachments                              *int
	LinkPreviews                                *bool
	EncryptedChannels                           *bool
	MCPOAuth                                    *identity.MCPOAuth
	MCPOAuthHosts                               *[]string
	MCPOwnerReading                             *bool
	DefaultAutonomy                             *identity.Autonomy
	AutonomyHeld                                *bool
	PollOptions                                 *int
	PollCreation                                *identity.Who
}

// change is one field of a Change: whether it is set and how it
// applies.
type change struct {
	field string
	set   bool
	apply func(*identity.Workspace) error
}

func (c Change) changes(l identity.Limits) []change {
	return append([]change{
		{"name", c.Name != nil, func(w *identity.Workspace) (err error) {
			w.Name, err = identity.NormalizeName("name", *c.Name)
			return err
		}},
		{"defaultLanguage", c.DefaultLanguage != nil, func(w *identity.Workspace) (err error) {
			w.DefaultLanguage, err = language(*c.DefaultLanguage)
			return err
		}},
		{"timeZone", c.TimeZone != nil, func(w *identity.Workspace) (err error) { w.TimeZone, err = timeZone(*c.TimeZone); return err }},
		{"channelCreation", c.ChannelCreation != nil, func(w *identity.Workspace) (err error) {
			w.ChannelCreation, err = who("channelCreation", c.ChannelCreation)
			return err
		}},
		{"groupCreation", c.GroupCreation != nil, func(w *identity.Workspace) (err error) {
			w.GroupCreation, err = who("groupCreation", c.GroupCreation)
			return err
		}},
		{"invitations", c.Invitations != nil, func(w *identity.Workspace) (err error) {
			w.Invitations, err = who("invitations", c.Invitations)
			return err
		}},
		{"emojiCreation", c.EmojiCreation != nil, func(w *identity.Workspace) (err error) {
			w.EmojiCreation, err = who("emojiCreation", c.EmojiCreation)
			return err
		}},
		{"serviceAccountCreation", c.ServiceAccountCreation != nil, func(w *identity.Workspace) (err error) {
			w.ServiceAccountCreation, err = who("serviceAccountCreation", c.ServiceAccountCreation)
			return err
		}},
		{"notifyAllMembers", c.NotifyAllMembers != nil, func(w *identity.Workspace) (err error) {
			w.NotifyAllMembers, err = bounded("notifyAllMembers", c.NotifyAllMembers, 0, maxNotifyAllMembers)
			return err
		}},
		{"editWindowMinutes", c.EditWindowMinutes != nil, func(w *identity.Workspace) (err error) {
			w.EditWindowMinutes, err = window("editWindowMinutes", c.EditWindowMinutes)
			return err
		}},
		{"deleteWindowMinutes", c.DeleteWindowMinutes != nil, func(w *identity.Workspace) (err error) {
			w.DeleteWindowMinutes, err = window("deleteWindowMinutes", c.DeleteWindowMinutes)
			return err
		}},
		{"maxUploadSize", c.MaxUploadSize != nil, func(w *identity.Workspace) (err error) {
			w.MaxUploadSize, err = bounded("maxUploadSize", c.MaxUploadSize, minUploadSize, l.MaxUploadSize)
			return err
		}},
		{"maxAttachmentsPerMessage", c.MaxAttachments != nil, func(w *identity.Workspace) (err error) {
			w.MaxAttachments, err = bounded("maxAttachmentsPerMessage", c.MaxAttachments, 1, l.MaxAttachments)
			return err
		}},
		{"linkPreviews", c.LinkPreviews != nil, func(w *identity.Workspace) error { w.LinkPreviews = *c.LinkPreviews; return nil }},
		{"encryptedChannels", c.EncryptedChannels != nil, func(w *identity.Workspace) error { w.EncryptedChannels = *c.EncryptedChannels; return nil }},
	}, slices.Concat(c.autonomyChanges(), c.mcpChanges(), c.pollChanges())...)
}

// autonomyChanges are the channels' default autonomy and the hold of
// every channel to propose (docs/explanation/documents-and-polls.md, "Autonomy").
func (c Change) autonomyChanges() []change {
	return []change{
		{"defaultAutonomy", c.DefaultAutonomy != nil, func(w *identity.Workspace) error {
			if !c.DefaultAutonomy.Valid() {
				return fmt.Errorf("%w: defaultAutonomy: act or propose", identity.ErrInvalidInput)
			}
			w.DefaultAutonomy = *c.DefaultAutonomy
			return nil
		}},
		{"autonomyHeld", c.AutonomyHeld != nil, func(w *identity.Workspace) error { w.AutonomyHeld = *c.AutonomyHeld; return nil }},
	}
}

// mcpChanges are the settings of MCP clients' OAuth sign-in (docs/explanation/mcp-oauth.md).
func (c Change) mcpChanges() []change {
	return []change{
		{"mcpOAuth", c.MCPOAuth != nil, func(w *identity.Workspace) error {
			if !c.MCPOAuth.Valid() {
				return fmt.Errorf("%w: mcpOAuth: off, on or hosts", identity.ErrInvalidInput)
			}
			w.MCPOAuth = *c.MCPOAuth
			return nil
		}},
		{"mcpOAuthHosts", c.MCPOAuthHosts != nil, func(w *identity.Workspace) (err error) { w.MCPOAuthHosts, err = hosts(*c.MCPOAuthHosts); return err }},
		{"mcpOwnerReading", c.MCPOwnerReading != nil, func(w *identity.Workspace) error { w.MCPOwnerReading = *c.MCPOwnerReading; return nil }},
	}
}

// pollChanges are the polls' settings (docs/explanation/documents-and-polls.md).
func (c Change) pollChanges() []change {
	return []change{
		{"pollOptions", c.PollOptions != nil, func(w *identity.Workspace) (err error) {
			w.PollOptions, err = bounded("pollOptions", c.PollOptions, 2, identity.MaxPollOptions)
			return err
		}},
		{"pollCreation", c.PollCreation != nil, func(w *identity.Workspace) (err error) {
			w.PollCreation, err = who("pollCreation", c.PollCreation)
			return err
		}},
	}
}

// apply changes w and returns the names of the fields it changed.
func (c Change) apply(w *identity.Workspace, l identity.Limits) ([]string, error) {
	var fields []string
	for _, ch := range c.changes(l) {
		if !ch.set {
			continue
		}
		if err := ch.apply(w); err != nil {
			return nil, err
		}
		fields = append(fields, ch.field)
	}
	return fields, nil
}

func language(raw string) (string, error) {
	if !slices.Contains(identity.Languages, raw) {
		return "", fmt.Errorf("%w: defaultLanguage: one of %s", identity.ErrInvalidInput, strings.Join(identity.Languages, ", "))
	}
	return raw, nil
}

// timeZone accepts IANA names; "Local" names the server's zone, not one.
func timeZone(raw string) (string, error) {
	if _, err := time.LoadLocation(raw); err != nil || raw == "" || raw == "Local" {
		return "", fmt.Errorf("%w: timeZone: not an IANA time zone", identity.ErrInvalidInput)
	}
	return raw, nil
}

func who(field string, w *identity.Who) (identity.Who, error) {
	if !w.Valid() {
		return "", fmt.Errorf("%w: %s: everyone or admins", identity.ErrInvalidInput, field)
	}
	return *w, nil
}

func window(field string, minutes *int) (int, error) {
	if *minutes < 0 || *minutes > maxWindowMinutes {
		return 0, fmt.Errorf("%w: %s: 0 to %d", identity.ErrInvalidInput, field, maxWindowMinutes)
	}
	return *minutes, nil
}

func bounded[T int | int64](field string, value *T, least, bound T) (T, error) {
	if *value < least || *value > bound {
		return 0, fmt.Errorf("%w: %s: %d to %d, the server's bound", identity.ErrInvalidInput, field, least, bound)
	}
	return *value, nil
}

// maxHosts bounds the hosts whose MCP clients may sign in.
const maxHosts = 50

// hosts are the redirect hosts of mcpOAuthHosts: lower-case DNS names
// (or localhost), each once, sorted.
func hosts(raw []string) ([]string, error) {
	if len(raw) > maxHosts {
		return nil, fmt.Errorf("%w: mcpOAuthHosts: at most %d", identity.ErrInvalidInput, maxHosts)
	}
	out := make([]string, 0, len(raw))
	for _, h := range raw {
		h = strings.ToLower(strings.TrimSpace(h))
		if !hostName(h) {
			return nil, fmt.Errorf("%w: mcpOAuthHosts: %q is no host name", identity.ErrInvalidInput, h)
		}
		out = append(out, h)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// hostName accepts a DNS name of letters, digits and hyphens.
func hostName(h string) bool {
	if h == "" || len(h) > 253 {
		return false
	}
	for label := range strings.SplitSeq(h, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
				return false
			}
		}
	}
	return true
}
