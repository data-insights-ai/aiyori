// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations

// EventAccessChanged tells a conversation's readers, on its own topic,
// that what it allows agents that are no member changed: its switch, a
// channel's grant for an agent, or a person's yes. It names the
// conversation only; the web app refetches its rules, its banner and,
// for a grant, its messages with the system line.
const EventAccessChanged = "agent_access.changed"

// EventSettingsChanged tells everyone signed in that the workspace's
// switch for mention without membership was turned; the web app
// refetches it.
const EventSettingsChanged = "agent_settings.changed"
