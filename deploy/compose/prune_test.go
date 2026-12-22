// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// releaseBackups fills dir with what a host's BACKUP_ROOT may hold
// besides the backup a release takes now: older backups before a
// release (the oldest naming the web image v0.9.1 for its rollback), and
// what only looks like one or is no backup of deploy.sh: a daily backup,
// a directory with more to its name, a symlink by a backup's name and
// what it points at, and a file.
func releaseBackups(t *testing.T, dir string) (older, others []string) {
	t.Helper()
	for _, name := range []string{"2026-01-01-before-v0.9.0", "2026-02-01-before-v0.9.2", "2026-02-10-before-v0.9.3-beta.1", "2026-02-15-before-v0.9.3-rc.1"} {
		writeFile(t, filepath.Join(dir, name, "SHA256SUMS"), "")
		older = append(older, filepath.Join(dir, name))
	}
	writeFile(t, filepath.Join(older[0], "images.env.previous"), "AIYORI_WEB_IMAGE=ghcr.io/o/aiyori-web:v0.9.1\n")
	for _, name := range []string{"2026-03-01", "2026-03-02-before-v0.9.2.copy", "2026-03-03-before-v0.9.3-rc", "2026-03-04-before-v0.9.3-alpha.1"} {
		writeFile(t, filepath.Join(dir, name, "SHA256SUMS"), "")
		others = append(others, filepath.Join(dir, name))
	}
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	writeFile(t, filepath.Join(elsewhere, "SHA256SUMS"), "")
	link := filepath.Join(dir, "2026-04-01-before-v0.9.3")
	if err := os.Symlink(elsewhere, link); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "2026-05-01-before-v0.9.4")
	writeFile(t, file, "notes")
	return older, append(others, link, filepath.Join(elsewhere, "SHA256SUMS"), file)
}

// hostImages are the images of a host that ran v0.9.0, v0.9.1 (web only
// here), the release before ("old") and v1.0.0 ("new"), and one of other
// software.
var hostImages = strings.Join([]string{
	"sha256:new ghcr.io/o/aiyori <none> " + sha("1"),
	"sha256:newweb ghcr.io/o/aiyori-web <none> " + sha("1"),
	"sha256:newpg ghcr.io/o/aiyori-postgres <none> " + sha("1"),
	"sha256:old ghcr.io/o/aiyori <none> " + sha("0"),
	"sha256:oldweb ghcr.io/o/aiyori-web <none> " + sha("0"),
	"sha256:oldpg ghcr.io/o/aiyori-postgres <none> " + sha("0"),
	"sha256:web091 ghcr.io/o/aiyori-web v0.9.1 <none>",
	"sha256:older ghcr.io/o/aiyori v0.9.0 " + sha("2"),
	"sha256:theirs nginx latest " + sha("5"),
}, "\n") + "\n"

// A release that passed keeps one way back: of the backups before a
// release only the one it took, and of the images only the running
// ones and those that backup's rollback starts. A rollback after a
// release that failed removes no backup, as the release before's
// schedule.sh knows no prune and its own way back is not the
// rollback's to choose: it removes only the failed release's images, and
// keeps every image a backup left names. Nothing else in BACKUP_ROOT,
// and no other software's image, goes.
func TestDeployKeepsOneWayBack(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		u          upgrade
		olderStay  bool
		wantRemove []string
	}{
		"after a release": {upgrade{running: "v0.9.3", upgradeEnv: "FROM=v0.9.0\nSTOP=\n", wantOK: true}, false,
			[]string{"ghcr.io/o/aiyori-web:v0.9.1", "ghcr.io/o/aiyori:v0.9.0", "ghcr.io/o/aiyori@" + sha("2")}},
		"after a rollback": {upgrade{running: "v0.9.3", upgradeEnv: "FROM=v0.9.0\nSTOP=\n", smokeFails: true}, true,
			[]string{"ghcr.io/o/aiyori-postgres@" + sha("1"), "ghcr.io/o/aiyori-web@" + sha("1"), "ghcr.io/o/aiyori:v0.9.0",
				"ghcr.io/o/aiyori@" + sha("1"), "ghcr.io/o/aiyori@" + sha("2")}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c.u.backups = physical(t, t.TempDir())
			c.u.images = hostImages
			rmLog := filepath.Join(t.TempDir(), "rm.log")
			c.u.settings = []string{"RM_LOG=" + rmLog}
			older, others := releaseBackups(t, c.u.backups)
			_, backup, out := c.u.run(t)
			if strings.Contains(out, "could be removed") {
				t.Errorf("the clean-up failed:\n%s", out)
			}
			if c.olderStay {
				others = append(others, older...)
			} else {
				for _, path := range older {
					absent(t, path)
				}
			}
			stay(t, append(others, filepath.Join(backup, "images.env.previous")))
			removed := strings.Fields(readFile(t, rmLog))
			slices.Sort(removed)
			if !slices.Equal(removed, c.wantRemove) {
				t.Errorf("removed %v, want %v\n%s", removed, c.wantRemove, out)
			}
		})
	}
}

// A clean-up that fails (here a BACKUP_ROOT the schedule refuses) is
// named, and the release stands.
func TestDeployReleaseStandsWhenTheCleanUpFails(t *testing.T) {
	t.Parallel()
	root, _, out := upgrade{running: "v0.9.3", upgradeEnv: "FROM=v0.9.0\nSTOP=\n", wantOK: true,
		settings: []string{"BACKUP_DIR=" + filepath.Join(t.TempDir(), "backup")}, backups: "/usr/aiyori"}.run(t)
	if !strings.Contains(out, "v1.0.0 runs, but not everything old could be removed") {
		t.Errorf("did not name the failed clean-up:\n%s", out)
	}
	assertFile(t, filepath.Join(root, "deploy", "compose", ".state", "release"), "v1.0.0\n")
}

// imageStore puts a docker into bin whose images are the lines "<id>
// <repository> <tag> <digest>" of bin/images (one line a reference) and
// whose containers are the lines "<container> <image id>" of
// bin/containers; `image rm` takes the reference out of images and logs
// it to RM_LOG (default bin/rm.log). Anything else goes to the docker
// bin had (releaseShims').
func imageStore(t *testing.T, bin, images, containers string) {
	t.Helper()
	if err := os.Rename(filepath.Join(bin, "docker"), filepath.Join(bin, "docker-host")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(bin, "images"), images)
	writeFile(t, filepath.Join(bin, "containers"), containers)
	writeScript(t, filepath.Join(bin, "docker"), `d=$(dirname "$0")
for last; do :; done
case "$1 $2" in
"image inspect")
	id=$(awk -v r="$last" '$2":"$3 == r || $2"@"$4 == r || $1 == r { print $1; exit }' "$d/images")
	[ -n "$id" ] || { echo "Error: No such image: $last" >&2; exit 1; }
	[ "$3" != --format ] || echo "$id" ;;
"ps -aq") cut -d ' ' -f 1 "$d/containers" ;;
"container inspect") shift 3; for c; do awk -v c="$c" '$1 == c { print $2 }' "$d/containers"; done ;;
"image ls") awk -v r="$last" '$2 == r' "$d/images" ;;
"image rm")
	echo "$last" >>"${RM_LOG:-$d/rm.log}"
	awk -v r="$last" '{ if ($2":"$3 == r) $3 = "<none>"; if ($2"@"$4 == r) $4 = "<none>" } $3 != "<none>" || $4 != "<none>"' "$d/images" >"$d/images.new"
	mv "$d/images.new" "$d/images" ;;
*) exec "$d/docker-host" "$@" ;;
esac
`)
}

// pruneHost is a host that runs the images "new" with a backup whose
// rollback starts "old", and Docker's images and containers as
// imageStore takes them.
func pruneHost(t *testing.T, images, containers string) (host, backup, bin string) {
	t.Helper()
	_, host = newHost(t, "NOW")
	backups := physical(t, t.TempDir())
	writeFile(t, filepath.Join(host, ".env"), "PUBLIC_HOST=chat.example.org\nBACKUP_ROOT="+backups+"\n"+imagesEnv("new"))
	backup = filepath.Join(backups, "2026-06-01-before-v1.0.0")
	writeFile(t, filepath.Join(backup, "images.env.previous"), imagesEnv("old"))
	writeFile(t, filepath.Join(backup, "deploy.previous.tar.gz"), "")
	bin = releaseShims(t, "", nil)
	imageStore(t, bin, images, containers)
	return host, backup, bin
}

func sha(c string) string { return "sha256:" + strings.Repeat(c, 64) }

// Of Aiyori's images only the running ones, those the kept backup's
// rollback starts and those a container uses stay; an older release's
// go by each of their references. Another software's images, and its
// reference to an image Aiyori's repository named too, stay.
func TestDeployPruneKeepsTheRunningAndTheRollbacksImages(t *testing.T) {
	t.Parallel()
	images := strings.Join([]string{
		"sha256:new ghcr.io/o/aiyori <none> " + sha("1"),
		"sha256:newweb ghcr.io/o/aiyori-web <none> " + sha("1"),
		"sha256:newpg ghcr.io/o/aiyori-postgres <none> " + sha("1"),
		"sha256:old ghcr.io/o/aiyori <none> " + sha("0"),
		"sha256:oldweb ghcr.io/o/aiyori-web <none> " + sha("0"),
		"sha256:older ghcr.io/o/aiyori v0.9.0 " + sha("2"),
		"sha256:older ghcr.io/o/aiyori <none> " + sha("2"),
		"sha256:used ghcr.io/o/aiyori-web v0.8.0 " + sha("3"),
		"sha256:shared ghcr.io/o/aiyori-postgres v0.8.0 <none>",
		"sha256:shared postgres 16 <none>",
		"sha256:other ghcr.io/o/aiyori-proxy v1 " + sha("4"),
		"sha256:theirs nginx latest " + sha("5"),
	}, "\n") + "\n"
	host, backup, bin := pruneHost(t, images, "c1 sha256:new\nc2 sha256:used\n")
	cmd := exec.CommandContext(t.Context(), filepath.Join(host, "deploy.sh"), "prune", backup)
	cmd.Env = hostEnv(bin)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("prune: %v\n%s", err, out)
	}
	assertFile(t, filepath.Join(bin, "rm.log"), "ghcr.io/o/aiyori:v0.9.0\nghcr.io/o/aiyori@"+sha("2")+"\nghcr.io/o/aiyori-postgres:v0.8.0\n")
	left := readFile(t, filepath.Join(bin, "images"))
	for _, want := range []string{"sha256:old ", "sha256:oldweb ", "sha256:used ", "sha256:shared postgres 16", "sha256:other ", "sha256:theirs "} {
		if !strings.Contains(left, want) {
			t.Errorf("%q went:\n%s", want, left)
		}
	}
}

// Without the running images on the host, or with a backup that is not
// complete, the clean-up removes nothing and fails.
func TestDeployPruneRemovesNothingItCannotPlace(t *testing.T) {
	t.Parallel()
	images := "sha256:older ghcr.io/o/aiyori v0.9.0 " + sha("2") + "\n"
	t.Run("without the running images", func(t *testing.T) {
		t.Parallel()
		host, backup, bin := pruneHost(t, images, "")
		cmd := exec.CommandContext(t.Context(), filepath.Join(host, "deploy.sh"), "prune", backup)
		cmd.Env = hostEnv(bin)
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "is not on this host; no image removed") {
			t.Errorf("err %v:\n%s", err, out)
		}
		absent(t, filepath.Join(bin, "rm.log"))
	})
	t.Run("with an incomplete backup", func(t *testing.T) {
		t.Parallel()
		host, backup, bin := pruneHost(t, images, "")
		older := filepath.Join(filepath.Dir(backup), "2026-01-01-before-v0.9.0")
		writeFile(t, filepath.Join(older, "SHA256SUMS"), "")
		if err := os.Remove(filepath.Join(backup, "deploy.previous.tar.gz")); err != nil {
			t.Fatal(err)
		}
		out, err := schedule(t, host, hostEnv(bin), "prune", backup)
		if err == nil || !strings.Contains(out, "no backup removed") {
			t.Errorf("err %v:\n%s", err, out)
		}
		if _, err := os.Stat(older); err != nil {
			t.Errorf("%s went: %v", older, err)
		}
	})
}

// stay checks that every path is still there, a symlink as itself.
func stay(t *testing.T, paths []string) {
	t.Helper()
	for _, path := range paths {
		if _, err := os.Lstat(path); err != nil {
			t.Errorf("%s went: %v", path, err)
		}
	}
}
