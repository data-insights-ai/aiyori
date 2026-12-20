// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package changelog

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"strings"
)

// releaseTag is a release's tag, as .github/workflows/release.yml takes it.
var releaseTag = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)$`)

// preReleaseTag is a pre-release's tag, a beta vX.Y.Z-beta.N or a release
// candidate vX.Y.Z-rc.N with N from 1: built and signed like a release,
// but never the base of the next one (Base) and without a section of
// CHANGELOG.md.
var preReleaseTag = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)-(?:beta|rc)\.[1-9]\d*$`)

// PreRelease reports whether version is a pre-release's tag.
func PreRelease(version string) bool { return preReleaseTag.MatchString(version) }

// Commit is a non-merge commit of the range.
type Commit struct {
	Hash string
	// Author is "Name <email>" as Git records it.
	Author string
	// Text is the whole message, subject, body and footers.
	Text string
	// Files are the paths the commit changed.
	Files []string
	// Patches are the changes (git diff -U0) of the files other than a lock
	// file, read only for a commit under Dependabot's name that changes
	// its files alone: the sign-off check exempts it by them.
	Patches map[string]string
	// Manifests are each package.json of such a commit before and after
	// it: the check tells its sections apart.
	Manifests map[string][2]string
}

// Subject is the message's first line.
func (c Commit) Subject() string {
	subject, _, _ := strings.Cut(strings.TrimLeft(c.Text, "\n"), "\n")
	return subject
}

// Repository reads a Git repository through the git command.
type Repository struct {
	Dir string
}

func (r Repository) git(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...) // #nosec G204 -- fixed git subcommands; the only variable is a tag of this repository
	cmd.Dir = r.Dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

// Base returns the newest release tag that HEAD contains, or "" before
// the first release.
func (r Repository) Base(ctx context.Context) (string, error) {
	out, err := r.git(ctx, "tag", "--merged", "HEAD", "--list", "v*", "--sort=-v:refname")
	if err != nil {
		return "", err
	}
	for tag := range strings.FieldsSeq(out) {
		if releaseTag.MatchString(tag) {
			return tag, nil
		}
	}
	return "", nil
}

// Unreleased lists the non-merge commits HEAD has and base has not (all
// of HEAD's when base is ""), oldest first, each with the files it changed.
//
// Each commit is read by its own calls instead of one log split on
// separators: a commit message may hold any separator byte, and a forged
// one could hide its own commit from the sign-off check or add a commit
// under another author.
func (r Repository) Unreleased(ctx context.Context, base string) ([]Commit, error) {
	rev := "HEAD"
	if base != "" {
		rev = base + "..HEAD"
	}
	hashes, err := r.git(ctx, "rev-list", "--no-merges", "--reverse", rev)
	if err != nil {
		return nil, err
	}
	var commits []Commit
	for hash := range strings.FieldsSeq(hashes) {
		c, err := r.commit(ctx, hash)
		if err != nil {
			return nil, err
		}
		commits = append(commits, c)
	}
	return commits, nil
}

// commit reads one commit. The author is the first line: a commit's
// header ends at a newline, so no author holds one, and
// --no-show-signature keeps a log.showSignature setting from printing
// before it. --no-renames lists a renamed file under both paths, so a
// rename onto an allowed path cannot hide the file it removes; -z keeps
// every path as Git stores it.
func (r Repository) commit(ctx context.Context, hash string) (Commit, error) {
	show, err := r.git(ctx, "show", "-s", "--no-show-signature", "--format=%an <%ae>%n%B", hash)
	if err != nil {
		return Commit{}, err
	}
	author, text, _ := strings.Cut(show, "\n")
	c := Commit{Hash: hash, Author: author, Text: strings.TrimSpace(text)}
	files, err := r.git(ctx, "diff-tree", "--root", "--no-commit-id", "--name-only", "-r", "--no-renames", "-z", hash)
	if err != nil {
		return Commit{}, err
	}
	for f := range strings.SplitSeq(files, "\x00") {
		if f != "" {
			c.Files = append(c.Files, f)
		}
	}
	if c.Author != Dependabot || slices.ContainsFunc(c.Files, func(f string) bool { return !dependencyFile(f) }) {
		return c, nil
	}
	c.Patches = map[string]string{}
	for _, f := range c.Files {
		if lockFile(f) {
			continue
		}
		// The path is literal, not a pattern; an external diff or a text
		// conversion of the user's configuration would show other lines.
		c.Patches[f], err = r.git(ctx, "--literal-pathspecs", "diff-tree", "--root", "--no-commit-id", "-p", "-U0", "--no-renames",
			"--no-ext-diff", "--no-textconv", "--no-color", hash, "--", f)
		if err != nil {
			return Commit{}, err
		}
		if path.Base(f) != "package.json" {
			continue
		}
		if c.Manifests == nil {
			c.Manifests = map[string][2]string{}
		}
		// cat-file, unlike show, converts no text. A file the parent lacks
		// (a root commit, a new file) stays empty, which is no update.
		before, _ := r.git(ctx, "cat-file", "blob", hash+"^:"+f)
		after, err := r.git(ctx, "cat-file", "blob", hash+":"+f)
		if err != nil {
			return Commit{}, err
		}
		c.Manifests[f] = [2]string{before, after}
	}
	return c, nil
}

// ReleaseBase is Base for the API checks, which must not pass by not
// seeing the history: it fails in a shallow clone, where the last tag and
// the commits since it are cut off. Complete history without a release
// tag is before the first release (a new repository): "".
func (r Repository) ReleaseBase(ctx context.Context) (string, error) {
	shallow, err := r.git(ctx, "rev-parse", "--is-shallow-repository")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(shallow) == "true" {
		return "", errors.New("the clone is shallow: the last release tag and the commits since it are missing (git fetch --unshallow --tags)")
	}
	return r.Base(ctx)
}
