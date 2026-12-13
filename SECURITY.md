# Security policy

## Reporting a vulnerability

Report vulnerabilities privately through GitHub: on the repository's
**Security** tab, choose **Report a vulnerability**. Do not open a public
issue or pull request for a security problem. Where that form is not
available, mail security@data-insights.ai.

Please include the affected version or commit, the steps to reproduce, and
the impact you expect.

We confirm receipt within 3 working days and tell you our assessment within
10 working days. A fix is released as soon as it is ready. We publish an
advisory once the fix is out, and credit you there unless you ask us not to.

## Supported versions

Only the latest release receives fixes, security fixes included; a fix
ships as its next patch. Releases follow semantic versioning, and a
minor release may break the API. Upgrade through every minor release:
from 0.2.x deploy the latest 0.3.x before any 0.4.x; patches within a
minor may be skipped. The rule and its reasons are in
[ADR 0033](docs/adr/0033-api-compatibility-and-versions.md), the steps in
[deploy/OPERATIONS.md](deploy/OPERATIONS.md) ("Deploy a release").

## Scope

In scope: this repository's code, its container images and the deployment
files under `deploy/`. Out of scope: third-party services you connect it to
(LLM providers, S3 storage, identity providers).

How the system is protected is described in
[docs/explanation/security.md](docs/explanation/security.md).
