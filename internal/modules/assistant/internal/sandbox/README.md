# sandbox

The assistant module's part for the run environment of skills' scripts
and the browser (`../../README.md`, `docs/adr/0010-agent-capabilities.md`):
the bounds and records of sandbox runs, the script runner, its inputs,
outputs and keys, in this package, with its own adapters under it
(`docs/adr/0018-feature-modules.md`, "Two levels"):

| Path | Holds |
|---|---|
| `*.go` | the part: `SandboxRuns`, `Sandbox`, `Placer`, `SandboxLimits`, `Admit`, `ScriptRunner` with `browse.mjs`, `ScriptInputs`, `RunOutputs`, `ScriptKeys`, `RunKeys`, `RunRecords` |
| `browser/` | hosts as Chromium reads them, so a rule on `browser/<host>` holds for every spelling |
| `opensandbox/` | the `Sandbox` port on OpenSandbox servers |
| `runfiles/` | the api's internal routes for a run's files and key, which only the work role reaches, and the work role's client of them |
| `proxy/` | the role `sandbox-proxy`: the internet sandboxes' only way out, to public addresses only |
| `docker/` | the role `docker-proxy`: the Docker API as OpenSandbox's servers may use it, their own sandboxes only |

`proxy/` and `docker/` are security boundaries of their own, each run as
a role of the binary next to what it guards. They import the standard
library and rho-kit only, nothing of Aiyori: not the module's root, not
another part, not this part's other adapters. So each stays small enough
to audit whole, and a change elsewhere in the assistant cannot widen what
it lets through. depguard's `sandbox-proxies-stand-alone` in
`.golangci.yml` holds that.
