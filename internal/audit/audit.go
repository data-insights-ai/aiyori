// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package audit is the audit log (ADR 0011): an append-only record of
// security-relevant actions, kept in rho-kit's HMAC-chained audit log. It
// knows no other module: identity and chat record through ports of their
// own that Service satisfies, and admins read it through Service.
package audit

import (
	"context"
	"time"
	"uuid"
)

// Action names what happened. The list is the contract's AuditAction.
type Action string

// The actions the log records.
const (
	SessionSignedIn       Action = "session.signed_in"
	SessionSignInFailed   Action = "session.sign_in_failed"
	SessionSignedOut      Action = "session.signed_out"
	SessionRevoked        Action = "session.revoked"
	SessionsRevoked       Action = "session.revoked_all"
	PasskeyRemoved        Action = "passkey.removed"
	InviteCreated         Action = "invite.created"
	InviteAccepted        Action = "invite.accepted"
	InviteMailResent      Action = "invite.mail_resent"
	APIKeyCreated         Action = "api_key.created"
	APIKeyRevoked         Action = "api_key.revoked"
	OAuthConsented        Action = "oauth.consented"
	OAuthRefused          Action = "oauth.refused"
	OAuthGrantEnded       Action = "oauth_grant.ended"
	OwnerAccessRequested  Action = "oauth.owner_access_requested"
	OwnerAccessDecided    Action = "oauth.owner_access_decided"
	OwnerRead             Action = "oauth.owner_read"
	OAuthClientRegistered Action = "oauth_client.registered"
	OAuthClientChanged    Action = "oauth_client.changed"
	OAuthClientDeleted    Action = "oauth_client.deleted"
	ServiceAccountCreated Action = "service_account.created"
	UserDisabled          Action = "user.disabled"
	UserEnabled           Action = "user.enabled"
	UserRoleChanged       Action = "user.role_changed"
	UserProfileChanged    Action = "user.profile_changed"
	GuestExtended         Action = "user.guest_extended"
	WorkspaceUpdated      Action = "workspace.updated"
	WorkspaceLogoSet      Action = "workspace.logo_set"
	WorkspaceLogoDeleted  Action = "workspace.logo_deleted"
	InternalHostAllowed   Action = "internal_host.allowed"
	InternalHostRemoved   Action = "internal_host.removed"
	SwitchChanged         Action = "switch.changed"
	ChannelCreated        Action = "channel.created"
	ChannelUpdated        Action = "channel.updated"
	MemberAdded           Action = "channel.member_added"
	MemberRemoved         Action = "channel.member_removed"
	ChannelGroupLinked    Action = "channel.group_linked"
	ChannelGroupUnlinked  Action = "channel.group_unlinked"
	ChannelPostersChanged Action = "channel.posters_changed"
	ChannelLabelAdded     Action = "channel.label_added"
	ChannelLabelRemoved   Action = "channel.label_removed"
	LabelCreated          Action = "label.created"
	LabelRenamed          Action = "label.renamed"
	LabelDeleted          Action = "label.deleted"
	MessageDeleted        Action = "message.deleted"
	MessageForwarded      Action = "message.forwarded"
	InteractionAnswered   Action = "interaction.answered"
	InteractionUpdated    Action = "interaction.updated"
	// A person voted on an anonymous poll: written at its closing, one
	// per voter, never with the choice or the time of the vote.
	PollVoted         Action = "poll.voted"
	AttachmentDeleted Action = "attachment.deleted"
	// The malware scanner found something in an upload, which is blocked;
	// or a file the scanner could not check in time was released
	// unscanned, as the admin chose (the scanning module).
	AttachmentBlocked            Action = "attachment.blocked"
	AttachmentReleased           Action = "attachment.released_unscanned"
	AssistantCreated             Action = "assistant.created"
	AssistantUpdated             Action = "assistant.updated"
	AssistantDisabled            Action = "assistant.disabled"
	AssistantEnabled             Action = "assistant.enabled"
	AssistantAnswered            Action = "assistant.answered"
	AssistantToolCalled          Action = "assistant.tool_called"
	AssistantHookCreated         Action = "assistant_hook.created"
	AssistantHookDeleted         Action = "assistant_hook.deleted"
	AssistantConfirmed           Action = "assistant_confirmation.decided"
	AssistantAnswerReviewed      Action = "assistant.answer_reviewed"
	AssistantObserved            Action = "assistant.observed"
	AssistantSummaryReset        Action = "assistant.summary_reset"
	AssistantAnswerStopped       Action = "assistant.answer_stopped"
	AssistantEvaluated           Action = "assistant.evaluation_started"
	AssistantInstructionsUpdated Action = "assistant_instructions.updated"
	AssistantTrustPolicyUpdated  Action = "assistant_trust_policy.updated"
	AIBillingUpdated             Action = "ai_billing.updated"
	AISearchUpdated              Action = "ai_search.updated"
	AIKeyCreated                 Action = "ai_key.created"
	AIKeyReplaced                Action = "ai_key.replaced"
	AIKeyLimitsSet               Action = "ai_key.limits_set"
	AIKeyDeleted                 Action = "ai_key.deleted"
	AIPersonLimitSet             Action = "ai_person_limit.set"
	AIPersonLimitRemoved         Action = "ai_person_limit.removed"
	SkillCreated                 Action = "skill.created"
	SkillReplaced                Action = "skill.replaced"
	SkillApproved                Action = "skill.approved"
	SkillDeleted                 Action = "skill.deleted"
	SkillRead                    Action = "skill.read"
	SkillScriptRun               Action = "skill.script_run"
	SkillProposalCreated         Action = "skill_proposal.created"
	SkillProposalAccepted        Action = "skill_proposal.accepted"
	SkillProposalRejected        Action = "skill_proposal.rejected"
	MessageProposalSent          Action = "message_proposal.sent"
	BrowserRun                   Action = "assistant.browser_run"
	CommandRun                   Action = "assistant.command_run"
	ConnectorServerCreated       Action = "connector_server.created"
	ConnectorServerDeleted       Action = "connector_server.deleted"
	ConnectorServerUpdated       Action = "connector_server.updated"
	ConnectorCreated             Action = "connector.created"
	ConnectorDeleted             Action = "connector.deleted"
	ConnectorConnected           Action = "connector.connected"
	ConnectorAccessesChanged     Action = "connector.accesses_changed"
	ConnectorDisconnected        Action = "connector.disconnected"
	ConnectorAppAdded            Action = "connector_app.added"
	ConnectorAppSecretReplaced   Action = "connector_app.secret_replaced" //nolint:gosec // an action's name, no credential
	ConnectorAppRemoved          Action = "connector_app.removed"
	ConnectorSkillsImported      Action = "connector.skills_imported"
	ConnectorCalled              Action = "connector.called"
	WebhookCreated               Action = "webhook.created"
	WebhookUpdated               Action = "webhook.updated"
	WebhookSecretRotated         Action = "webhook.secret_rotated"
	WebhookDeleted               Action = "webhook.deleted"
	WebhookPaused                Action = "webhook.paused"
	MeetingAppSet                Action = "meeting_app.set"
	MeetingAppDeleted            Action = "meeting_app.deleted"
	MyMailSearched               Action = "my_mail.searched"
	MyMailRead                   Action = "my_mail.read"
	// A person put a reply to one of their own mails into their Gmail as
	// a draft.
	MyMailDraftCreated Action = "my_mail.draft_created"
	// A person, or their assistant with their yes, changed their own Google
	// account: sent a mail, changed a mail's labels, created, changed or
	// deleted a calendar event, created or changed a Drive file, edited a
	// document, spreadsheet or presentation.
	MyMailSent           Action = "my_mail.sent"
	MyMailLabelsChanged  Action = "my_mail.labels_changed"
	CalendarEventCreated Action = "calendar_event.created"
	CalendarEventUpdated Action = "calendar_event.updated"
	CalendarEventDeleted Action = "calendar_event.deleted"
	DriveFileCreated     Action = "drive_file.created"
	DriveFileUpdated     Action = "drive_file.updated"
	DocumentEdited       Action = "document.edited"
	MeetingFeedConnected Action = "meeting_feed.connected"
	MeetingFeedUpdated   Action = "meeting_feed.updated"
	MeetingFeedDeleted   Action = "meeting_feed.deleted"
	// A person started a video call.
	MeetingCallCreated Action = "meeting_call.created"
	// An admin changed where Google Meet's calls' events come in.
	MeetingCallSettingsSet Action = "meeting_call_settings.set"
	GifProviderUpdated     Action = "gif_provider.updated"
	// An admin changed how dictation works or its speech-to-text service.
	DictationSettingsUpdated Action = "dictation_settings.updated"
	// An admin changed whether and how uploads are scanned for malware.
	ScanningSettingsUpdated Action = "scanning_settings.updated"
	// An admin set up or replaced, or removed, the installation's OAuth
	// app of a built-in connector.
	ConnectorInstallationAppSet     Action = "connector_installation_app.set"
	ConnectorInstallationAppRemoved Action = "connector_installation_app.removed"
	EmojiAdded                      Action = "emoji.added"
	EmojiDeleted                    Action = "emoji.deleted"
	// A channel's workflow was created, got a new version or name, was
	// enabled, paused (by a person, because its owner was erased, or by its
	// runs: an owner who lost the rights a step needs, failures in a row) or
	// deleted (docs/adr/0037-workflows.md).
	WorkflowCreated Action = "workflow.created"
	WorkflowChanged Action = "workflow.changed"
	WorkflowEnabled Action = "workflow.enabled"
	WorkflowPaused  Action = "workflow.paused"
	WorkflowDeleted Action = "workflow.deleted"
	// A workflow run started, was canceled or retried by a person, and a
	// step of a run acted for the workflow's owner.
	WorkflowRunStarted  Action = "workflow_run.started"
	WorkflowRunCanceled Action = "workflow_run.canceled"
	WorkflowRunRetried  Action = "workflow_run.retried"
	WorkflowStepActed   Action = "workflow_step.acted"
	// A person applied an assistant template; each part's own operation
	// records its entry beside it (docs/explanation/templates.md).
	AssistantTemplateApplied Action = "assistant_template.applied"
	AssistantTemplateRemoved Action = "assistant_template.removed"
	// A document was created or deleted (docs/adr/0038-documents.md), and an
	// admin changed the workspace's policy for them.
	DocumentCreated       Action = "document.created"
	DocumentDeleted       Action = "document.deleted"
	DocumentPolicyUpdated Action = "document_policy.updated"
	// A data set was created, changed or deleted, one of the setting own
	// called its tool for a reader (docs/explanation/data-sets.md), and an
	// admin changed the workspace's policy for them.
	DataSetCreated       Action = "data_set.created"
	DataSetUpdated       Action = "data_set.updated"
	DataSetDeleted       Action = "data_set.deleted"
	DataSetSourceCalled  Action = "data_set.source_called"
	DataSetPolicyUpdated Action = "data_set_policy.updated"
	// An admin changed the workspace's policy for workflows.
	WorkflowPolicyUpdated Action = "workflow_policy.updated"
	// A channel's owner or an admin changed the channel's own workflow
	// limits and run-data retention.
	WorkflowLimitsUpdated Action = "workflow_limits.updated"
	// End-to-end encryption (docs/adr/0006-end-to-end-encryption.md): a
	// person set up or reset their keys, regenerated their recovery code
	// (a new backup key), added or removed a passkey of the backup or
	// recovered it on a device, and added or removed a device; a member
	// skipped a commit of a channel's group no browser could apply, or reset
	// the group, starting its next generation.
	EncryptionKeysSet         Action = "encryption.keys_set"
	EncryptionRecoveryRenewed Action = "encryption.recovery_code_regenerated"
	EncryptionPasskeyAdded    Action = "encryption.passkey_added"
	EncryptionPasskeyRemoved  Action = "encryption.passkey_removed"
	EncryptionBackupRecovered Action = "encryption.backup_recovered"
	EncryptionDeviceAdded     Action = "encryption.device_added"
	EncryptionDeviceRemoved   Action = "encryption.device_removed"
	EncryptionCommitSkipped   Action = "encryption.commit_skipped"
	EncryptionGroupReset      Action = "encryption.group_reset"
	// A channel was shared with another workspace, connected, or sharing
	// ended (docs/explanation/shared-channels.md).
	ChannelShareCreated   Action = "channel_share.created"
	ChannelShareConnected Action = "channel_share.connected"
	ChannelShareEnded     Action = "channel_share.ended"
	// The retention policies changed, a person exported their data, an
	// account was deleted (docs/adr/0016-retention-and-personal-data.md).
	RetentionUpdated        Action = "retention.updated"
	ChannelRetentionUpdated Action = "channel.retention_updated"
	PersonalDataExported    Action = "personal_data.exported"
	UserDeleted             Action = "user.deleted"
	GroupCreated            Action = "group.created"
	GroupUpdated            Action = "group.updated"
	GroupDeleted            Action = "group.deleted"
	GroupMemberAdded        Action = "group.member_added"
	GroupMemberRemoved      Action = "group.member_removed"
	GroupClaimSet           Action = "group.claim_set"
	GroupClaimFailed        Action = "group.claim_failed"
	SignOnProviderCreated   Action = "sign_on_provider.created"
	SignOnProviderUpdated   Action = "sign_on_provider.updated"
	SignOnProviderDeleted   Action = "sign_on_provider.deleted"
	SignOnRulesUpdated      Action = "sign_on.rules_updated"
	SignOnEmergencyChanged  Action = "sign_on.emergency_changed"
	SignOnAccountClaimed    Action = "sign_on.account_claimed"
	SignOnLinked            Action = "sign_on.linked"
	SignOnUnlinked          Action = "sign_on.unlinked"
	SignOnLoggedOut         Action = "sign_on.logged_out"
	// An admin connected a provider's provisioning (SCIM), rotated its
	// token, removed it or adopted an account for it; the provider
	// created, changed (the fields' names), deactivated or removed one, or
	// it or an admin's new adoption moved its link to a new id (previous
	// and externalId, the subjects).
	ScimConnectionCreated Action = "scim.connection_created"
	ScimTokenRotated      Action = "scim.token_rotated" //nolint:gosec // an action's name, no credential
	ScimConnectionDeleted Action = "scim.connection_deleted"
	ScimAccountAdopted    Action = "scim.account_adopted"
	ScimUserCreated       Action = "scim.user_created"
	ScimUserUpdated       Action = "scim.user_updated"
	ScimUserDeactivated   Action = "scim.user_deactivated"
	ScimUserRemoved       Action = "scim.user_removed"
	ScimUserRelinked      Action = "scim.user_relinked"
	// A notice about an account that its person must get did not go
	// (details mail, the identity.NoticeKind, and reason: send_failed after
	// the delivery worker's attempts, no_recipient, no_mail_server); the
	// target is the account.
	AccountMailFailed Action = "account_mail.failed"
	// An archive of an import from Mattermost was stored, by an admin or
	// the operator on the host (Details "by"), with its size; an import
	// finished or failed, with its counts; an admin mapped people of a run,
	// with how many, and each one onto an existing account, with the
	// import's and the account's ids.
	ImportCreated      Action = "import.created"
	ImportFinished     Action = "import.finished"
	ImportPeopleMapped Action = "import.people_mapped"
	ImportPersonMapped Action = "import.person_mapped"
	// A compliance account created, changed or released a legal hold, or
	// changed the holds' settings; asked for, got or downloaded an
	// export. Each names the reason given (the holds module).
	HoldCreated          Action = "hold.created"
	HoldUpdated          Action = "hold.updated"
	HoldReleased         Action = "hold.released"
	HoldSettingsUpdated  Action = "hold.settings_updated"
	HoldExportRequested  Action = "hold.export_requested"
	HoldExportFinished   Action = "hold.export_finished"
	HoldExportDownloaded Action = "hold.export_downloaded"
	// ChainKeyRotated is written by rho-kit's audit log itself, when a new
	// chain key seals its first entry (RecordRotation); modules never record it.
	ChainKeyRotated Action = "auditlog.chain_key_rotated"
)

// Historic actions: no longer written, as their features are gone
// (docs/explanation/connectors.md) or moved under another name (the internal
// hosts), but kept so the
// entries recorded before still list, filter, show their label and go
// into a hold's export. The log is immutable.
const (
	// An admin connected the organization at a tool (domain-wide
	// delegation) or removed that connection.
	MeetingDelegationSet     Action = "meeting_delegation.set"
	MeetingDelegationDeleted Action = "meeting_delegation.deleted"
	// A Google connection the meetings module kept before Google became a
	// built-in connector was handed over or dropped.
	MeetingConnectionRemoved Action = "meeting_connection.removed"
	// A group was linked to a Google Group, or following it failed.
	GroupGoogleSet    Action = "group.google_set"
	GroupGoogleFailed Action = "group.google_failed"
	// A team mailbox's settings, connection, mode, stop and replies.
	MailboxSettingsChanged Action = "mailbox.settings_changed"
	MailboxConnected       Action = "mailbox.connected"
	MailboxModeChanged     Action = "mailbox.mode_changed"
	MailboxDisconnected    Action = "mailbox.disconnected"
	MailboxStopped         Action = "mailbox.stopped"
	MailboxMailSent        Action = "mailbox.mail_sent"
	// An admin allowed or removed an internal host while the integrations
	// module kept the list; the workspace keeps it now (InternalHost*).
	IntegrationHostAllowed Action = "integration_host.allowed"
	IntegrationHostRemoved Action = "integration_host.removed"
	// An event rule, a webhook's resume or a registered slash command
	// changed through the operations 0.5.0 removed: they are workflows now
	// (ADR 0037).
	AssistantEventRuleCreated Action = "assistant_event_rule.created"
	AssistantEventRuleUpdated Action = "assistant_event_rule.updated"
	AssistantEventRuleDeleted Action = "assistant_event_rule.deleted"
	WebhookResumed            Action = "webhook.resumed"
	CommandCreated            Action = "slash_command.created"
	CommandUpdated            Action = "slash_command.updated"
	CommandSecretRotated      Action = "slash_command.secret_rotated"
	CommandDeleted            Action = "slash_command.deleted"
)

// Outcome is how the action ended.
type Outcome string

// The outcomes; the zero Outcome records as OutcomeSuccess.
const (
	OutcomeSuccess Outcome = "success"
	OutcomeFailure Outcome = "failure"
	OutcomeDenied  Outcome = "denied"
)

// Entry is what a module records. It names identifiers, never content or
// secrets (A.8.12): Details holds ids, names of fields, roles and scopes.
type Entry struct {
	Action Action
	// Target is what it was done to, as a path: "channels/<id>".
	Target string
	// Actor is the account that acted; zero when it is unknown (a failed
	// sign-in) or the operator (Details "by").
	Actor uuid.UUID
	// KeyID is the API key the actor used; zero for a browser session.
	KeyID   uuid.UUID
	Outcome Outcome
	Details map[string]string
}

// Event is a recorded entry as admins read it.
type Event struct {
	ID        string
	At        time.Time
	Actor     uuid.UUID
	KeyID     uuid.UUID
	Action    Action
	Target    string
	Outcome   Outcome
	IP        string
	RequestID string
	Details   map[string]string
}

// Request is where an action came from: the request id and the client's
// address. The api puts it into every request's context (WithRequest).
type Request struct {
	ID string
	IP string
}

type requestKey struct{}

// WithRequest returns ctx carrying r for the entries recorded in it.
func WithRequest(ctx context.Context, r Request) context.Context {
	return context.WithValue(ctx, requestKey{}, r)
}

// RequestFrom is where the action of ctx came from; zero outside a request.
func RequestFrom(ctx context.Context) Request {
	r, _ := ctx.Value(requestKey{}).(Request)
	return r
}

// Filter narrows a listing; zero fields match everything. Since and
// Until are both included.
type Filter struct {
	Actor uuid.UUID
	// About keeps the entries that name the account anywhere: as actor,
	// in the target or in the details.
	About        uuid.UUID
	Action       Action
	Since, Until time.Time
}

// Page is one page of events, newest first, and the cursor of the next,
// empty after the last.
type Page struct {
	Items []Event
	Next  string
}
