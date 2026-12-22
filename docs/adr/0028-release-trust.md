# 0028 Release trust

## Context

A host downloads `images.env`, the bundle `deploy-vX.Y.Z.tar.gz` and the
images, and must know the project released them. A keyless signature of
the release workflow alone is not enough: whoever may push a `v*` tag
can point it at a commit with a changed `release.yml`.

## Decision

A release is a commit on `main` built by the release workflow from a
`v*` tag; a pre-release, `vX.Y.Z-beta.N` or `vX.Y.Z-rc.N`, is one too,
trusted by the same checks with its own tag in the pins. Before reading anything downloaded,
`deploy/compose/deploy.sh verify` checks:

1. The tag's commit, per GitHub's API, is `main`'s head or an ancestor.
   A hotfix from a release tag joins `main` in the same push as its tag,
   by a merge that keeps `main`'s tree.
2. `images.env` and the bundle carry a Sigstore certificate pinned to
   the GitHub OIDC issuer, `release.yml@refs/tags/vX.Y.Z`, the trigger
   `push`, the workflow ref `refs/tags/vX.Y.Z`, the repository and the
   workflow's commit, which must equal the tag's commit.
3. The images and SBOMs carry the same pins (cosign).

The workflow builds only a commit on which CI passed (for a hotfix, CI
runs on its branch before the tag), and publishes a version once: an
existing release, or a version tag in the registry on another run's
image, stops it, so no run signs other images under the same tag. An
attempt that failed between the image tags and the GitHub release goes
on with "Re-run failed jobs", which keeps the run's images, within the
day its build files are kept. Hosts deploy by digest
(`images.env`), never by the version tag; GitHub's immutable releases
keep a published release's assets. The workflow also attests build
provenance.
`dev/release.sh` signs the annotated tag only when the maintainer's git
signs tags, and says which.

This rests on:

- **Branch protection on `main`**: a pull request with a code owner's
  review (`.github/CODEOWNERS`) and passing CI, no force push or
  deletion, not enforced for admins (`enforce_admins: false`), so admins
  and their agents push `main` directly.
- **A ruleset on `v*` tags**: only the Admin role creates, moves or
  deletes one.

Until both are active (a public repository or paid plan), no
collaborator gets write access. `deploy/OPERATIONS.md` ("Deploy a
release") has the `gh api` calls.

## Alternatives

- **Personal SSH tag signatures**: a laptop key, every host updated per
  maintainer change, and git checks only a tag's last signature block.
- **The workflow identity alone**: whoever pushes a tag picks the
  workflow that signs.
