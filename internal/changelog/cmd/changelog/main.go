// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Command changelog checks commit messages, and their sign-off under the
// contributor license agreement, and writes CHANGELOG.md from them
// (internal/changelog):
//
//	changelog check                   every commit since the last release (make lint-commits)
//	changelog message FILE            one message, as the commit-msg hook gets it (make hooks)
//	changelog base                        the last release tag, an empty line before the first; fails in a shallow clone
//	changelog api BASE CHANGES [VERSION]  a breaking API change is marked and fits the version (make api-breaking)
//	changelog surface FILE [BASE]         the public surface beyond REST, at BASE or now, as OpenAPI for oasdiff (make api-changes)
//	changelog write VERSION [CHANGES]     the release's section into CHANGELOG.md, a pre-release's notes to stdout (make changelog)
//	changelog notes vX.Y.Z                the release's section, for the GitHub release
//
// VERSION is a release vX.Y.Z or a pre-release of it, vX.Y.Z-beta.N or
// vX.Y.Z-rc.N, which is checked as its release and has no section of
// CHANGELOG.md.
//
// CHANGES is `oasdiff changelog --format json` from the last release's
// api/openapi.yaml to this one and from its surface beyond REST to this
// one's: paths in the repository, separated by commas. BASE is what
// `changelog base` printed, so oasdiff and the checks read the same tag.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/data-insights-ai/aiyori/internal/changelog"
)

const file = "CHANGELOG.md"

var errUsage = errors.New("usage: changelog check | message FILE | base | api BASE CHANGES [vX.Y.Z] | surface FILE [BASE] |" +
	" write vX.Y.Z [CHANGES] | notes vX.Y.Z")

func main() {
	if err := run(context.Background(), ".", os.Args[1:], os.Stdout, time.Now()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if errors.Is(err, errUsage) {
			os.Exit(2)
		}
		os.Exit(1)
	}
}

func run(ctx context.Context, dir string, args []string, out io.Writer, now time.Time) error {
	if !validArgs(args) {
		return errUsage
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	repo := changelog.Repository{Dir: dir}
	switch args[0] {
	case "check":
		return check(ctx, root, repo)
	case "message":
		raw, err := os.ReadFile(arg(args, 1)) // #nosec G304 G703 -- the path Git hands the hook
		if err != nil {
			return err
		}
		if err := changelog.CheckMessage(string(raw)); err != nil {
			return fmt.Errorf("commit message: %w (CONTRIBUTING.md, Commit messages)", err)
		}
		return nil
	case "base":
		base, err := repo.ReleaseBase(ctx)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, base)
		return err
	case "api":
		return checkAPI(ctx, root, repo, arg(args, 1), arg(args, 2), arg(args, 3))
	case "surface":
		return surface(ctx, root, repo, arg(args, 1), arg(args, 2))
	case "write":
		return write(ctx, root, repo, out, arg(args, 1), arg(args, 2), now)
	case "notes":
		text, err := root.ReadFile(file)
		if err != nil {
			return err
		}
		notes, err := changelog.Notes(string(text), arg(args, 1))
		if err != nil {
			return err
		}
		_, err = io.WriteString(out, notes)
		return err
	}
	return errUsage
}

// validArgs: a command and its argument; check and base take none, write
// an optional second, api two and an optional third.
func validArgs(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "check", "base":
		return len(args) == 1
	case "api":
		return len(args) == 3 || len(args) == 4
	case "write", "surface":
		return len(args) == 2 || len(args) == 3
	}
	return len(args) == 2
}

// checkAPI fails on a breaking API change since base that no commit
// marks and, given the version to release, on a break that version may
// not ship. An empty base is before the first release: nothing to compare.
func checkAPI(ctx context.Context, root *os.Root, repo changelog.Repository, base, path, version string) error {
	changes, err := readAPIChanges(root, path)
	if err != nil {
		return err
	}
	commits, err := repo.Unreleased(ctx, base)
	if err != nil {
		return err
	}
	if err := changelog.CheckAPI(changes, commits); err != nil {
		return err
	}
	if version != "" {
		return changelog.CheckVersion(changes, commits, base, version)
	}
	return nil
}

// readAPIChanges reads the changes of each file of paths, a
// comma-separated list: the REST contract's and the rest of the surface's.
func readAPIChanges(root *os.Root, paths string) ([]changelog.APIChange, error) {
	var all []changelog.APIChange
	for path := range strings.SplitSeq(paths, ",") {
		raw, err := root.ReadFile(path)
		if err != nil {
			return nil, err
		}
		changes, err := changelog.ParseAPIChanges(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		all = append(all, changes...)
	}
	return all, nil
}

func check(ctx context.Context, root *os.Root, repo changelog.Repository) error {
	base, err := repo.Base(ctx)
	if err != nil {
		return err
	}
	commits, err := repo.Unreleased(ctx, base)
	if err != nil {
		return err
	}
	if err := changelog.Check(commits); err != nil {
		return fmt.Errorf("commit messages since %.12s are not Conventional Commits (CONTRIBUTING.md, Commit messages):\n%w", base, err)
	}
	text, err := root.ReadFile(changelog.SignaturesFile)
	if err != nil {
		return err
	}
	signers, err := changelog.Signers(string(text))
	if err != nil {
		return err
	}
	if err := changelog.CheckSignedOff(commits, signers); err != nil {
		return fmt.Errorf("commits since %.12s are not signed off under the contributor license agreement (CONTRIBUTING.md):\n%w", base, err)
	}
	return nil
}

func write(ctx context.Context, root *os.Root, repo changelog.Repository, out io.Writer, version, changesPath string, now time.Time) error {
	text, err := root.ReadFile(file)
	if err != nil {
		return err
	}
	var api []changelog.APIChange
	if changesPath != "" {
		if api, err = readAPIChanges(root, changesPath); err != nil {
			return err
		}
	}
	base, err := repo.Base(ctx)
	if err != nil {
		return err
	}
	commits, err := repo.Unreleased(ctx, base)
	if err != nil {
		return err
	}
	notes, err := changelog.UnreleasedNotes(string(text))
	if err != nil {
		return err
	}
	section, err := changelog.Section(changelog.Release{
		Version: version, Date: now.UTC().Format(time.DateOnly), Notes: notes, First: base == "", Commits: commits, API: api,
	})
	if err != nil {
		return err
	}
	// A pre-release's notes go to its tag and its GitHub release
	// (dev/release.sh), not into CHANGELOG.md: the release writes its
	// section from the same commits, and Unreleased stays for it.
	if changelog.PreRelease(version) {
		body, err := changelog.Notes(section, version)
		if err != nil {
			return err
		}
		_, err = io.WriteString(out, body)
		return err
	}
	updated, err := changelog.Insert(string(text), section)
	if err != nil {
		return err
	}
	return root.WriteFile(file, []byte(updated), 0o600)
}

// arg is the i-th argument, "" for an optional one left out.
func arg(args []string, i int) string {
	if i < len(args) {
		return args[i]
	}
	return ""
}

// surface writes the public surface beyond REST at base, or now for "",
// to path as OpenAPI, for oasdiff (make api-changes).
func surface(ctx context.Context, root *os.Root, repo changelog.Repository, path, base string) error {
	files, err := repo.SurfaceFiles(ctx, base)
	if err != nil {
		return err
	}
	if base != "" {
		for _, name := range changelog.Unsnapshotted(files) {
			fmt.Fprintf(os.Stderr, "api-changes: %s is not in %s and cannot be generated at that tag; "+
				"what it covers is compared from the first release that has it\n", name, base)
		}
	}
	doc, err := changelog.Surface(files)
	if err != nil {
		return err
	}
	return root.WriteFile(path, doc, 0o600)
}
