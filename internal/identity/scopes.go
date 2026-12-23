// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity

// The scopes an API key can carry, as the contract derives them from its
// tags (ADR 0009): "<tag>:read" and "<tag>:write", and an area's admin
// scopes "<tag>:admin-read" and "<tag>:admin-write". Code that checks one
// (Principal.Allows, Principal.Doing) names it here rather than spelling
// it out, so a renamed tag fails a test (httpapi's, which holds this list to
// the contract's) instead of silently closing what a key may do.
const (
	ScopeSystemRead         = "system:read"
	ScopeIdentityRead       = "identity:read"
	ScopeIdentityWrite      = "identity:write"
	ScopeWorkspaceRead      = "workspace:read"
	ScopeChatRead           = "chat:read"
	ScopeChatWrite          = "chat:write"
	ScopeNotificationsRead  = "notifications:read"
	ScopeNotificationsWrite = "notifications:write"
	ScopeProposalsRead      = "proposals:read"
	ScopeProposalsWrite     = "proposals:write"
	ScopeIntegrationsRead   = "integrations:read"
	ScopeIntegrationsWrite  = "integrations:write"
	ScopeComplianceRead     = "compliance:read"
	ScopeComplianceWrite    = "compliance:write"
	ScopeAssistantRead      = "assistant:read"
	ScopeAssistantWrite     = "assistant:write"
	ScopeBillingRead        = "billing:read"
	ScopeBillingWrite       = "billing:write"
	ScopeSkillRead          = "skill:read"
	ScopeSkillWrite         = "skill:write"
	// ScopeAssistantConfirmationWrite approves an assistant's call that
	// waits for the person, on top of assistant:write (hooks.Service.Decide):
	// no preset grants it (docs/explanation/trust-rules.md).
	ScopeAssistantConfirmationWrite = "assistant-confirmation:write"
	ScopeConnectorRead              = "connector:read"
	ScopeConnectorWrite             = "connector:write"
	ScopeDictationRead              = "dictation:read"
	ScopeDictationWrite             = "dictation:write"
	ScopeScanningRead               = "scanning:read"
	ScopeEncryptionRead             = "encryption:read"
	ScopeEncryptionWrite            = "encryption:write"
	ScopeCalendarRead               = "calendar:read"
	ScopeCalendarWrite              = "calendar:write"
	ScopeDriveRead                  = "drive:read"
	ScopeDriveWrite                 = "drive:write"
	ScopeDocumentsRead              = "documents:read"
	ScopeDocumentsWrite             = "documents:write"
	ScopeMyMailRead                 = "my-mail:read"
	ScopeMyMailWrite                = "my-mail:write"
	ScopeHoldsRead                  = "holds:read"
	ScopeHoldsWrite                 = "holds:write"
	ScopeMeetingsWrite              = "meetings:write"
	ScopeChannelDocumentsRead       = "channel-documents:read"
	ScopeChannelDocumentsWrite      = "channel-documents:write"
	ScopeChannelDocumentsAdminRead  = "channel-documents:admin-read"
	ScopeChannelDocumentsAdminWrite = "channel-documents:admin-write"
	ScopeMemoryRead                 = "memory:read"
	ScopeMemoryWrite                = "memory:write"
	ScopeScheduleRead               = "schedule:read"
	ScopeScheduleWrite              = "schedule:write"
	ScopeWorkflowRead               = "workflow:read"
	ScopeWorkflowWrite              = "workflow:write"
	ScopeTemplateRead               = "template:read"
	ScopeTemplateWrite              = "template:write"
	ScopeAgentRead                  = "agent:read"
	ScopeAgentWrite                 = "agent:write"
	ScopeScimRead                   = "scim:read"
	ScopeScimWrite                  = "scim:write"
)

// The areas' admin scopes, an admin account's only (IsAdminScope).
const (
	ScopeIdentityAdminRead      = "identity:admin-read"
	ScopeIdentityAdminWrite     = "identity:admin-write"
	ScopeWorkspaceAdminRead     = "workspace:admin-read"
	ScopeWorkspaceAdminWrite    = "workspace:admin-write"
	ScopeChatAdminWrite         = "chat:admin-write"
	ScopeAuditAdminRead         = "audit:admin-read"
	ScopeIntegrationsAdminRead  = "integrations:admin-read"
	ScopeIntegrationsAdminWrite = "integrations:admin-write"
	ScopeComplianceAdminWrite   = "compliance:admin-write"
	ScopeAgentAdminRead         = "agent:admin-read"
	ScopeAgentAdminWrite        = "agent:admin-write"
	ScopeAssistantAdminRead     = "assistant:admin-read"
	ScopeAssistantAdminWrite    = "assistant:admin-write"
	ScopeBillingAdminRead       = "billing:admin-read"
	ScopeBillingAdminWrite      = "billing:admin-write"
	ScopeSkillAdminRead         = "skill:admin-read"
	ScopeSkillAdminWrite        = "skill:admin-write"
	ScopeConnectorAdminRead     = "connector:admin-read"
	ScopeConnectorAdminWrite    = "connector:admin-write"
	ScopeDictationAdminWrite    = "dictation:admin-write"
	ScopeScanningAdminWrite     = "scanning:admin-write"
	ScopeScimAdminRead          = "scim:admin-read"
	ScopeScimAdminWrite         = "scim:admin-write"
	ScopeWorkflowAdminRead      = "workflow:admin-read"
	ScopeWorkflowAdminWrite     = "workflow:admin-write"
)
