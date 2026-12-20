---
id: REL-1
title: Betas while features land, candidates only once complete
status: open
depends: []
---

A candidate (`-rc.N`) promises that the version is complete; until
then a pre-release on our instance is a beta. Semver orders `-beta.N`
before `-rc.N`, so a version takes betas first and never one after its
first candidate. From 0.6.0 on.

Done when:

- `dev/release.sh`, `release_pattern` (`deploy/upgrade.sh`), the release
  workflow and `deploy.sh` take `vX.Y.Z-beta.N` like a candidate: notes
  in `build/release/`, a pre-release never "latest", deployable to a
  Compose host; `release.sh` refuses a beta once a candidate of the
  same version is tagged.
- The release skill says when each applies; `make lint test` passes; a
  reviewer's SHIP (deploy configuration).
