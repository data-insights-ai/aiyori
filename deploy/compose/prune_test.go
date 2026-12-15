// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// releaseBackups fills dir with what a host's BACKUP_ROOT may hold
// besides the backup a release takes now: older backups before a
// release, which go, and what only looks like one or is no backup of
// deploy.sh, which stays: a daily backup, a directory with more to its
// name, a symlink by a backup's name and what it points at, and a file.
func releaseBackups(t *testing.T, dir string) (gone, kept []string) {
	t.Helper()
	for _, name := range []string{"2026-01-01-before-v0.9.0", "2026-02-01-before-v0.9.2"} {
		writeFile(t, filepath.Join(dir, name, "SHA256SUMS"), "")
		gone = append(gone, filepath.Join(dir, name))
	}
	for _, name := range []string{"2026-03-01", "2026-03-02-before-v0.9.2.copy", "2026-03-03-before-v0.9.3-rc"} {
		writeFile(t, filepath.Join(dir, name, "SHA256SUMS"), "")
		kept = append(kept, filepath.Join(dir, name))
	}
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	writeFile(t, filepath.Join(elsewhere, "SHA256SUMS"), "")
	link := filepath.Join(dir, "2026-04-01-before-v0.9.3")
	if err := os.Symlink(elsewhere, link); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "2026-05-01-before-v0.9.4")
	writeFile(t, file, "notes")
	return gone, append(kept, link, filepath.Join(elsewhere, "SHA256SUMS"), file)
}

// A release that passed, and a rollback after one that failed, keep one
// way back: of the backups before a release only the one this release
// took (the backup the rollback went to), and nothing else in
// BACKUP_ROOT goes.
func TestDeployKeepsOnlyTheBackupBeforeTheRunningRelease(t *testing.T) {
	for name, u := range map[string]upgrade{
		"after a release":  {running: "v0.9.3", upgradeEnv: "FROM=v0.9.0\nSTOP=\n", wantOK: true},
		"after a rollback": {running: "v0.9.3", upgradeEnv: "FROM=v0.9.0\nSTOP=\n", smokeFails: true},
	} {
		t.Run(name, func(t *testing.T) {
			u.backups = physical(t, t.TempDir())
			gone, kept := releaseBackups(t, u.backups)
			_, backup, out := u.run(t)
			if strings.Contains(out, "could be removed") || !strings.Contains(out, "schedule.sh: removed "+gone[0]) {
				t.Errorf("the clean-up failed:\n%s", out)
			}
			for _, path := range gone {
				absent(t, path)
			}
			for _, path := range append(kept, filepath.Join(backup, "images.env.previous")) {
				if _, err := os.Lstat(path); err != nil {
					t.Errorf("%s went: %v\n%s", path, err, out)
				}
			}
		})
	}
}

// A clean-up that fails (here a BACKUP_ROOT the schedule refuses) is
// named, and the release stands.
func TestDeployReleaseStandsWhenTheCleanUpFails(t *testing.T) {
	root, _, out := upgrade{running: "v0.9.3", upgradeEnv: "FROM=v0.9.0\nSTOP=\n", wantOK: true, backups: "/usr/aiyori",
		settings: []string{"BACKUP_DIR=" + filepath.Join(t.TempDir(), "backup")}}.run(t)
	if !strings.Contains(out, "v1.0.0 runs, but not everything old could be removed") {
		t.Errorf("did not name the failed clean-up:\n%s", out)
	}
	assertFile(t, filepath.Join(root, "deploy", "compose", ".state", "release"), "v1.0.0\n")
}

// pruneHost is a host that runs the images "new" with a backup whose
// rollback starts "old", and a docker whose images are the lines "<id>
// <repository> <tag> <digest>" of the file images (one line a
// reference) and whose containers are the lines "<container> <image id>"
// of the file containers. `image rm` removes the reference from images
// and logs it to rm.log.
func pruneHost(t *testing.T, images, containers string) (host, backup, bin string) {
	t.Helper()
	_, host = newHost(t, "NOW")
	backups := physical(t, t.TempDir())
	writeFile(t, filepath.Join(host, ".env"), "PUBLIC_HOST=chat.example.org\nBACKUP_ROOT="+backups+"\n"+imagesEnv("new"))
	backup = filepath.Join(backups, "2026-06-01-before-v1.0.0")
	writeFile(t, filepath.Join(backup, "images.env.previous"), imagesEnv("old"))
	writeFile(t, filepath.Join(backup, "deploy.previous.tar.gz"), "")
	bin = releaseShims(t, "", nil)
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
	echo "$last" >>"$d/rm.log"
	awk -v r="$last" '{ if ($2":"$3 == r) $3 = "<none>"; if ($2"@"$4 == r) $4 = "<none>" } $3 != "<none>" || $4 != "<none>"' "$d/images" >"$d/images.new"
	mv "$d/images.new" "$d/images" ;;
*) exit 0 ;;
esac
`)
	return host, backup, bin
}

func sha(c string) string { return "sha256:" + strings.Repeat(c, 64) }

// Of Aiyori's images only the running ones, those the kept backup's
// rollback starts and those a container uses stay; an older release's
// go by each of their references. Another software's images, and its
// reference to an image Aiyori's repository named too, stay.
func TestDeployPruneKeepsTheRunningAndTheRollbacksImages(t *testing.T) {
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
	images := "sha256:older ghcr.io/o/aiyori v0.9.0 " + sha("2") + "\n"
	t.Run("without the running images", func(t *testing.T) {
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
