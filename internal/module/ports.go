// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module

import (
	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	chatpostgres "github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/chat/reactions"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Ports are the core ports a module may implement
// (docs/adr/0018-feature-modules.md, "The slots"):
// each field an exported interface of the core package that calls it, nil
// when the module implements none. internal/app wires every field through
// its table of setters (corePorts) and refuses one two modules set.
type Ports struct {
	// Previews shows link previews (previews module); chat shows none
	// without it.
	Previews chat.Previews
	// Attached says which messages something of the module lives by
	// (documents module), which chat then does not delete; none do without
	// it.
	Attached chat.Attached
	// Answers enqueues chat's answers, observers and stops in the
	// transaction of the message that asks for them (assistant module, in
	// the api and the work role); without it a mention of an assistant
	// fails.
	Answers chatpostgres.AnswerQueue
	// WorkspaceSearch answers chat's search of the workspace by meaning
	// (assistant module); without it the search is not found.
	WorkspaceSearch search.WorkspaceSearch
	// Groups resolves group mentions and channels' group adds (groups
	// module); chat knows no group without it.
	Groups chat.Groups
	// Delivery shows a person's choice of web push and the email digest
	// (delivery module); notify shows neither on without it.
	Delivery notify.Delivery
	// EmojiNames checks a reaction's custom emoji (emoji module); chat
	// knows none without it.
	EmojiNames reactions.EmojiNames
	// GroupClaims sets the groups a sign-on provider's group claim
	// manages at each sign-in (groups module); a sign-in changes no group
	// without it.
	GroupClaims signon.GroupClaims
	// Holds names the legal holds in force (holds module), which chat keeps
	// from its removals and compliance names in an erasure, when it is a
	// compliance.Hold too; chat keeps nothing back without it.
	Holds chat.Holds
	// EncryptionPolicy answers whether the organization forbids new end-to-end
	// encrypted channels (holds module, docs/explanation/legal-holds.md); nothing forbids them
	// without it.
	EncryptionPolicy chat.EncryptionPolicy
	// Epochs is the MLS delivery service chat asks before it takes an
	// encrypted message (encryption module); without it no channel is
	// encrypted.
	Epochs chat.Epochs
	// SeatKeys names the keys of the devices in a channel's MLS group, by
	// which chat checks a request for a ballot token (encryption module);
	// without it no anonymous poll of an encrypted channel takes a vote.
	SeatKeys chat.SeatKeys
	// AccountMail mails a person at their account's address the link that
	// recovers it and the notice of a new passkey or API key (delivery
	// module, with a mail server); without it only the operator recovers an
	// account and nobody is told of a new credential.
	AccountMail identity.AccountMail
	// AuditRuns names who asked an assistant's run (assistant module, in
	// the api), by which the api checks the entries the work role hands
	// over; without it they name nobody who asked.
	AuditRuns audit.Runs
	// Scanner checks uploads for malware (scanning module); without it
	// every upload is ready once stored.
	Scanner files.Scanner
	// Invocations admits and logs every agent a message asks, and what an
	// agent that is no member reads and writes (invocations module, in the
	// api and the work role, ADR 0040); without it no agent that is no
	// member answers.
	Invocations chat.Invocations
	// Runtimes derive the runtime identity shows of a service account
	// (invocations module, ADR 0040); without it every one shows none.
	Runtimes identity.Runtimes
}
