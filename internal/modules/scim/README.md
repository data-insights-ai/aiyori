# scim

Provisioning over SCIM 2.0 (RFC 7643, RFC 7644; docs/explanation/provisioning.md): Okta and
Microsoft Entra ID create, change, deactivate and delete accounts and
groups. A feature module (ADR 0018) that keeps nothing: identity's part
`internal/identity/provisioning` holds the connections and decides what a
managed account may change, the groups module holds the groups.

| Path | Holds |
|---|---|
| `scim.go` | `ModuleName`; the ports `Provisioning` (identity's part) and `Groups` (the groups module's service) |
| `internal/protocol/` | the resources, filters (`attr eq "value"`), PATCH (add, replace, remove, a value object without a path, value-filtered paths, Entra's `"False"`), the discovery resources and the error and list messages |
| `internal/httpapi/` | the endpoint under `/api/v1/scim/v2` (`Users`, `Groups`, `ServiceProviderConfig`, `ResourceTypes`, `Schemas`), and the contract's operations of the connections (`api/modules/scim.yaml`) |
| `scimtest/` | the recorded request sequences of Okta and Entra (`testdata/`) and their replay, for the endpoint's tests and the api's on PostgreSQL |
| `wire/` | `Module()`: the endpoint (`x-access: key`, the per-key limit) and the operations |

- Only a connection's key provisions (`provisioning.Service.Caller`);
  any other key gets 403.
- A PATCH is applied to the resource as it is and the result set through
  identity or the groups module, so an attribute Aiyori keeps nothing of
  changes nothing.
- To change how a provider's requests are read, record its sequence in
  `scimtest/testdata/` and replay it.
