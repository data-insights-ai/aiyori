# groups

User groups (docs/explanation/user-groups.md) such as `@backend`: a unique handle, a display
name and people as members, mentioned as `<@group:id>`, added to a
channel at once or linked to it, so the channel follows the group. A
feature module (ADR 0018) behind the core port `chat.Groups`; chat never
imports it, and without the module a group mention reaches nobody.

| Path | Holds |
|---|---|
| `*.go` | `Group`, `Service` (`Groups`, `Group`, `Create`, `Update`, `AddMember`, `RemoveMember`, `Delete`; the groups an identity provider manages, `ManagedGroups`, `ManagedGroup`, `CreateManaged`, `ReplaceManaged`, `DeleteManaged` in `managed.go`, which the scim module calls; `GroupMembers` and `GroupNames`, chat's port; `MemberOf` and `EraseMember`, the personal data; `Join` and `Part`, every change of members, with its event; `Follow`, which the module's hearing calls, in `follow.go`); its ports `Store`, `People`, `Workspace`, `Audit`, `Providers`, `Channels` |
| `claims/` | the groups a sign-on provider's group claim manages: `SetClaim` (admins) and `ApplyClaims`, identity's port `signon.GroupClaims`, run after each sign-in |
| `internal/postgres/` | the schema `groups` (`groups`, with `claim_provider` and `claim`; `members`) and the api login's rights (`rights.txt`) |
| `internal/httpapi/` | the operations of `api/modules/groups.yaml` (tag `identity`, so the same scopes); `Personal` |
| `groupstest/` | the in-memory store and enabled people for tests |
| `wire/` | `Module()`: the build and its `Provides` with `Ports.Groups` and `Ports.GroupClaims` (which changes no group while the module is switched off), the events it emits and hears (`Emits`, `Hears`), and chat's `GroupLinks` as its `Channels` |

- A group is managed by hand, by an identity provider over SCIM (docs/explanation/provisioning.md), or by a sign-on provider's group claim, never by two; a managed
  group's members change only through its manager (409 otherwise).
- Every change of members writes `group.member_added` or
  `group.member_removed` to the outbox; the module hears them and has
  chat's linked channels follow (`Follow`).
- Members are people of the organization, read through identity; the
  module reads no schema but its own.
