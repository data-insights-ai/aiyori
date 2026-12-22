# 0009 API keys and scopes

## Decision

- **Keys.** Scripts and AI agents act through bearer keys (rho-kit
  `security/apikey`). Only a hash of the secret is stored, the token is
  shown once, and every key expires. An MCP client a person connects
  holds an OAuth grant instead ([OAuth for MCP clients](../explanation/mcp-oauth.md)), which follows every rule
  here for a key.
- **Owner.** A key belongs to a person or a **service account** (no
  address, passkeys or sessions) and never may more than its account. An
  admin creates the workspace's service accounts; a person, where the
  workspace lets everyone, their own for an AI tool: a member owned by
  them, whose keys only they issue, disabled with them.
- **Scopes come from the contract's tags**: `<tag>:read` for GET,
  `<tag>:write` for the rest. A middleware checks them per operation and
  refuses an operation it does not know. Related operations share a tag,
  so the scope list follows the API without a decision per operation.
- **Admin rights per area.** An area where admins may more has
  `<tag>:admin-read` and `<tag>:admin-write`, for admin accounts only. A
  key acts as admin only with the admin scope of the current operation's
  area and level, set in one place, the scopes middleware. A browser
  session's admin keeps every admin right.
- **Later work runs with the key that started it.** A job started by a
  key (an assistant's answer, a slash command, a recurring task, a
  scheduled message, ...) keeps the key's id, and each step is checked
  against the key's scopes as an operation would be. A revoked or
  expired key stops its queued work. A workflow is no such work: it is
  its owner's, not the key's that enabled it, and runs on after the key
  ends; what sends data out or acts permanently runs unattended only
  after its owner confirmed it in a browser session (ADR 0037).
- **A key limited to channels** calls only operations marked
  `x-channels: true`, held to its channels, and never acts
  workspace-wide. An unmarked operation is closed to it, so a new one
  cannot skip the decision. Assistants get their keys this way ([Agent tools and sandbox](../explanation/agent-tools.md)).
- **What creates or restores access needs a browser session**
  (`x-api-key: false`): keys, service accounts, invitations, sessions,
  enabling an account, changing a role, a provisioning connection ([Provisioning over SCIM](../explanation/provisioning.md)). A leaked key cannot mint access that outlives its revocation.
  Taking access away works with an admin key, except disabling an
  admin, so a leaked key cannot lock every admin out.
- **Disabling an account** ends its sessions and keys at once; enabling
  never revives them.
- **Approving an assistant's call** needs, on top of `assistant:write`,
  a scope of its own (`assistant-confirmation:write`, [Trust rules](../explanation/trust-rules.md)) that no
  preset grants: an agent with it approves the calls of runs it started
  itself. Refusing a call or answering a question needs only
  `assistant:write`. The operation names the extra scope
  (`x-also-scopes`), and its service checks it.
- **Agents.** An operation on an agent of either runtime (`/agents`,
  ADR 0040) needs the scope of the agent's runtime only:
  `assistant:read` or `assistant:write` for a hosted agent,
  `identity:read` or `identity:write` for an external one. The key
  needs one of them to call it (`x-runtime-scopes`); its service checks
  the one of the agent it acts on.
- **Run keys.** A skill's script that reads its channel gets a key of the
  person who asked, for its one run ([Agent tools and sandbox](../explanation/agent-tools.md)), with read scopes and the
  run's channel; the person's yes is the consent.

## Alternatives

- **Scopes per operation in the contract**: every new operation needs a
  decision and the list drifts.
- **OAuth client credentials** for scripts: right for third-party apps,
  more than one organization's scripts need. The interactive flow for
  tools a person uses is [OAuth for MCP clients](../explanation/mcp-oauth.md).
- **Keys that manage keys**: one leaked key becomes permanent access.
- **One admin scope**: a key that only moderates channels could also
  read the audit log and change workspace rules.
