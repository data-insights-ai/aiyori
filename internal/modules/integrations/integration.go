// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package integrations connects outside tools to the chat: incoming
// webhooks post into a channel, outgoing webhooks send a channel's
// messages to a URL, and slash commands call a URL from the composer.
// Each integration posts as its own service account. Outside calls go
// through the Sender port, whose adapter enforces the egress rules
// (docs/adr/0013-egress.md).
package integrations

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/mentions"

	"github.com/data-insights-ai/aiyori/internal/module"
)

// ModuleName is the module's name: its schema, fragment and what the
// modules that need it name (Module.Needs).
const ModuleName = "integrations"

// Kind is what an integration is.
type Kind string

// The kinds. Webhooks belong to a channel, an account webhook to a
// service account (it sends what reaches the account); commands work in
// every channel.
const (
	KindIncoming Kind = "incoming"
	KindOutgoing Kind = "outgoing"
	KindCommand  Kind = "command"
	KindAccount  Kind = "account"
	// A workflow's own row (its webhook trigger's token and the generation
	// of its signing secret) and a URL its call step sends to (workflows.go).
	KindWorkflow Kind = "workflow"
	KindEndpoint Kind = "endpoint"
)

// Integration is a webhook or a slash command. Its secrets are not kept:
// an incoming token only as its hash, a signing secret not at all (it is
// derived from the service's key and SecretSalt).
type Integration struct {
	ID   uuid.UUID
	Kind Kind
	// Name is a webhook's name or a command's name without the slash.
	Name string
	// ChannelID is the channel of a webhook; zero for a command and an
	// account webhook.
	ChannelID uuid.UUID
	// AccountID is the service account that posts for it; of an account
	// webhook, the account it sends for, which posts nothing through it.
	AccountID    uuid.UUID
	URL          string
	TriggerWords []string
	Description  string
	ArgumentHint string
	Visibility   module.SlashVisibility
	TokenHash    []byte
	SecretSalt   []byte
	// Bearer is the bearer token sent with each request, sealed
	// (ChangeBearer); nil without one. Never answered.
	Bearer []byte
	// Privileged: an admin created it or last changed its URL. Only then
	// may it reach a listed internal host and notify a whole channel.
	Privileged bool
	// Overrides: an incoming webhook's messages may name the display name
	// and emoji they show under (chat.Persona). Whoever manages the
	// webhook sets it.
	Overrides bool
	// PausedAt: a channel owner's webhook paused when its creator's
	// account was disabled or left its channel; it neither delivers nor
	// accepts posts until an owner or admin resumes it. Nil while it works.
	PausedAt *time.Time
	// PauseNotified are the owners the pause told (notify), whose notices
	// the resume settles; empty while it works.
	PauseNotified []uuid.UUID
	// CreatedBy is who created it or last resumed it.
	// WorkflowID is the workflow of a workflow's row or endpoint, which
	// its CreatedBy names too; Generation counts its signing secret's
	// rotations (WorkflowSalt).
	WorkflowID uuid.UUID
	Generation int
	CreatedBy  uuid.UUID
	CreatedAt  time.Time
	// CopiedAt: the upgrade to 0.5.0 copied the webhook into a workflow of
	// its id (ADR 0037), which keeps this row as its own; it fires only as
	// that workflow. Nil for every other row.
	CopiedAt *time.Time
	// CopiedVisibility is a retired copied command's visibility as it was
	// copied, which SetCopySource restores.
	CopiedVisibility module.SlashVisibility
}

// Issued is an integration with its new secrets, which are shown only
// once: an incoming webhook's token (and URL) and signing secret, or the
// signing secret of the others.
type Issued struct {
	Integration
	Secret string
	// URL is where an incoming webhook is posted to, token included.
	URL string
	// SigningSecret signs what goes to an incoming webhook's action URL
	// (the answers to its messages' buttons and forms).
	SigningSecret string
}

// NewWebhook is what a webhook is created with; URL and TriggerWords only
// for an outgoing one.
type NewWebhook struct {
	Kind         Kind
	Name         string
	URL          string
	TriggerWords []string
	Overrides    bool
	// BearerToken is set when not nil and not empty (ChangeBearer).
	BearerToken *string
}

// WebhookChange is what changes of a webhook; nil keeps it.
type WebhookChange struct {
	URL          *string
	TriggerWords *[]string
	Overrides    *bool
	BearerToken  *string
}

// NewCommand is what a slash command is registered with.
type NewCommand struct {
	Name         string
	Description  string
	ArgumentHint string
	URL          string
	Visibility   module.SlashVisibility
	BearerToken  *string
}

// CommandChange is what changes of a command; nil keeps it.
type CommandChange struct {
	Description  *string
	ArgumentHint *string
	URL          *string
	Visibility   *module.SlashVisibility
	BearerToken  *string
}

const (
	maxURL          = 2048
	maxTriggerWords = 10
)

// Invalid is the ErrInvalidInput of field breaking rule, in the form every
// module answers with, so a client reads which field to fix.
func Invalid(field, rule string) error {
	return fmt.Errorf("%w: %s: %s", ErrInvalidInput, field, rule)
}

// NormalizeText trims raw and checks it has min to max characters.
// normalizeText is raw as mentions.ShortText takes it, or the rule for field.
func NormalizeText(field, raw string, minLen, maxLen int) (string, error) {
	text, err := mentions.ShortText(raw, minLen, maxLen)
	if err != nil {
		return "", Invalid(field, err.Error())
	}
	return text, nil
}

// CheckURL accepts an absolute http or https URL with a host and no user
// information. It says nothing about where the URL leads: the egress
// guard decides that when connecting.
func CheckURL(field, raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || len(raw) > maxURL || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil {
		return "", Invalid(field, "an http or https URL with a host and without user information")
	}
	return u.String(), nil
}

// NormalizeTriggerWords trims, lowercases and deduplicates; a trigger word
// is one word, since it is compared with a message's first word.
func NormalizeTriggerWords(raw []string) ([]string, error) {
	if len(raw) > maxTriggerWords {
		return nil, Invalid("triggerWords", fmt.Sprintf("at most %d", maxTriggerWords))
	}
	words := make([]string, 0, len(raw))
	for _, w := range raw {
		word, err := NormalizeText("triggerWords", w, 1, 40)
		if err != nil || strings.ContainsFunc(word, unicode.IsSpace) {
			return nil, Invalid("triggerWords", "1 to 40 characters without spaces each")
		}
		if word = strings.ToLower(word); !slices.Contains(words, word) {
			words = append(words, word)
		}
	}
	return words, nil
}

// Triggers reports whether a message fires a webhook: always without
// trigger words, else when its first word is one of them.
func Triggers(words []string, markdown string) bool {
	if len(words) == 0 {
		return true
	}
	var first string
	for word := range strings.FieldsSeq(markdown) {
		first = strings.ToLower(strings.TrimRightFunc(word, unicode.IsPunct))
		break
	}
	return slices.Contains(words, first)
}

var commandName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// NormalizeCommandName is a slash command's name as it is kept: lowercase,
// without the leading slash, and of the letters a person can type after
// one; another name is invalid.
func NormalizeCommandName(raw string) (string, error) {
	name := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(raw), "/"))
	if !commandName.MatchString(name) {
		return "", Invalid("name", "1 to 32 of a-z, 0-9 and -, starting with a letter")
	}
	return name, nil
}

// ValidVisibility is a visibility a registered command may have.
func ValidVisibility(v module.SlashVisibility) bool {
	return v == module.SlashPublic || v == module.SlashPrivate
}

// IsCall reports whether d is a workflow's call: a delivery of a
// workflow's endpoint, or one with a body through the row of a webhook
// the upgrade copied into a workflow, which is that workflow's endpoint
// for its URL. The release before skips such a delivery: it names no
// message.
func IsCall(i Integration, d Delivery) bool {
	return i.Kind == KindEndpoint || d.Body != nil
}

// Workflow is the workflow a row serves: a workflow's own row's and
// endpoint's, or a copied webhook's, which has its workflow's id; zero
// for every other row.
func (i Integration) Workflow() uuid.UUID {
	if i.CopiedAt != nil {
		return i.ID
	}
	return i.WorkflowID
}
