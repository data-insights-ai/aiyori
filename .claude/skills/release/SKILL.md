---
name: release
description: Release Aiyori (gate on merged main, changelog, tag, image workflow) and deploy a release to a Compose host or a Kubernetes cluster. Use for every release or deploy.
---

# Release and deploy

Two scripts do the steps; this skill is the order and the judgement
between them. `deploy/OPERATIONS.md` is the source for a host. A
release happens only when the maintainer decides it is time for one; an
agent never starts one on its own.

1. **Choose the version** (semver, ADR 0033). A patch when nothing
   breaks the public API; when something does (oasdiff ERR on the REST
   contract, or a commit marked `!`), the next minor in 0.x (0.1.x →
   0.2.0) or the next major from 1.0. `make api-breaking` lists the
   breaking REST changes since the last tag. Then `deploy/upgrade.env`,
   which every host reads (ADR 0034), committed on `main` before the
   gate: `FROM` the latest release of the minor before for a new minor;
   `STOP` this version when the release before must stop first (a
   contraction `-- contract:`, a re-wrap it cannot open). The release
   script refuses a new minor whose `FROM` is not the latest release of
   the minor before, and a contraction that `STOP` does not name. A
   release that changes the cluster's part
   (`deploy/kubernetes/sandbox/cluster`, such as OpenSandbox's CRDs)
   sets `CLUSTER` in `deploy/kubernetes/upgrade.env` to this version;
   the script refuses it otherwise.
2. **Gate and notes.** Before it, seed the local stack from the last
   release: `git checkout <last tag>`, `make dev-up`, a short `make load`
   (docs/how-to/run-a-load-test.md), then back to `main`. On merged
   `main`:
   `make release-notes VERSION=vX.Y.Z`. It refuses anything but a clean
   `main` equal to `origin/main`, a feature `dev/unfinished.txt` still names
   (merged before it is complete; the change that completes it deletes its
   line), and a version that may not ship the API
   changes since the last tag, runs the gate: `make check-generated`
   (generated code committed), `make lint test`, every fuzz target
   (`make fuzz`), then the integration and e2e suites side by side (logs
   in `build/release/`), runs the migrations once against that seed
   (`make dev-up` of this commit; a lock that waits past `lock_timeout`
   or a slow rewrite shows there), reports the Go coverage of the unit and
   integration tests, then writes the version's section of
   `CHANGELOG.md` from the commits and oasdiff's API changes. A fuzz
   finding is a bug: fix it with its input in `testdata/fuzz` (`fix-bug`).
   Fix a failure on `main` first. A failure from outside the commit (a
   port another process holds, which the gate names with its PID) needs
   only the same command again: on the same commit, Go and Node (for
   integration also the same `aiyori-postgres` image, which the gate
   builds from the commit before anything else) it reuses the
   passes of the unit, fuzz, integration and e2e suites
   (`build/release/passes`) and says which; a HEAD or working tree that
   changes during the run keeps no pass and gates nothing; check-generated, lint (the
   vulnerability databases, the tags), the migrations and the notes run
   each time. `FRESH=1` runs everything.
3. **Edit the notes** into what a person reads: group by area, merge
   commits that are one change, phrase for users and admins, name every
   step a deploy needs (a contraction, a new setting). Leave nothing out
   a user notices; add nothing the commits do not hold. Keep the "API
   changes" section: it is what an API client needs; each breaking entry
   says what the client does instead.
4. **Tag.** `make release-tag VERSION=vX.Y.Z` (an agent sets
   `RELEASE_TRAILERS` to its trailers). It builds the docs, commits
   `chore(release): vX.Y.Z` signed off, tags it (signed if git's
   `tag.gpgSign` is set; it says which), pushes and follows the release
   workflow, which builds, scans and signs the images and publishes
   `images.env` and the `deploy/` bundle, both signed by the workflow. When the scan stops it, take the
   fix that exists (a dependency, a package floor in the Dockerfile, a
   newer base digest); only a third-party finding without an upstream
   fix goes into the image's `grype.yaml`, with a reason and a date at
   most a month ahead. Then release the fixed commit as the next version
   (step 1). The cosign a host verifies with is pinned with its sha256
   sums in `deploy/OPERATIONS.md` ("Deploy a release") and
   `docs/tutorials/install-on-a-server.md`; when a cosign release fixes
   verification or a security issue, move both pins together (the sums
   from that release's `cosign_checksums.txt`, once it is 7 days old).
5. **Deploy.** On a Compose host: `deploy/compose/deploy.sh release
   vX.Y.Z` (verifies the workflow's signatures, stops the release before
   when `upgrade.env` says so, backs up, unpacks `deploy/`, starts,
   smoke-tests, verifies the audit chain, and rolls back to the backup by
   itself when a step fails). On Kubernetes:
   `deploy/kubernetes/cluster.sh <cluster overlay> vX.Y.Z` on a shared
   platform first, then `deploy/kubernetes/deploy.sh <overlay> vX.Y.Z`
   per instance, the same sequence as Jobs (OPERATIONS.md,
   "Kubernetes", "Install and upgrade"). A step the notes name beyond
   these is a gap: make it part of the sequence.
6. **Verify.** The health endpoints report the new version and no alert
   fires (OPERATIONS.md, "Monitoring"). Otherwise "Roll back".

## Hotfix

Only the latest release gets fixes (ADR 0033, SECURITY.md). When `main`
can ship as the next patch (nothing since the tag breaks the API or is
unfit to release), fix it there with `fix-bug` and release it as above.
Otherwise patch from the release tag:

1. Fix on `main` first with `fix-bug` (failing test, fix, review), so
   the next release has it too.
2. Branch from the latest tag in a worktree, named by the next patch:
   `git worktree add .worktrees/hotfix/vX.Y.Z -b hotfix/vX.Y.Z vX.Y.W`,
   where vX.Y.Z is vX.Y.W's next patch. Take the fix over with
   `git cherry-pick -x -s <commit>`; nothing else: the release steps refuse
   a merge and any commit that is not a `cherry-pick -x` of a commit on
   `main` with the same patch (`git patch-id`); there is no override. A
   pick that needs resolving goes onto `main` first in a form that
   applies cleanly. Run `make lint test` and push the branch. The
   release workflow builds only a commit on which CI passed, so step 5
   pushes the release commit to the branch, runs CI there by dispatch
   and waits for it before it pushes the tag.
3. Gate and notes on the branch: `make release-notes VERSION=vX.Y.Z`
   refuses anything but the latest tag's next patch on a branch that
   starts from it, and runs the same gate as a release
   (`check-generated`, `lint test`, fuzz, integration and e2e, coverage)
   and the API check, which allows no break in a patch.
4. Edit the notes: the fix, and that it is a hotfix of vX.Y.W.
5. `make release-tag VERSION=vX.Y.Z` commits and tags on the branch,
   never switching to `main`, which another worktree has checked out.
   The release workflow and every host take a tag only on `main` (ADR
   0028), so it pushes the tag together with a merge into `main` that
   keeps `main`'s tree as it is (`Merge tag 'vX.Y.Z'`, `-s ours`): the
   fix is there already, and nothing unreviewed reaches `main`. The push
   is atomic; when it fails nothing was pushed, and
   `dev/release.sh push vX.Y.Z` tries again against `main` as it is then.
   Bring the release's `CHANGELOG.md` section to `main` afterwards as a
   commit of its own, reviewed like any other. Remove the worktree and
   the branch.
6. Deploy and verify as above. A security fix gets its advisory once it
   is out (SECURITY.md).

After an incident (an outage, data loss, a vulnerability exploited or
reported, a release rolled back), write a postmortem from
`docs/reference/postmortem-template.md`.
