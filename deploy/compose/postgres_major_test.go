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

// majorHost makes h a host on PostgreSQL 18 whose image "new" is 19. Its
// Docker keeps the majors that have data in bin/data and, as the image
// does, starts no server beside another major's data alone. MOVE_FAILS makes
// the move fail; NO_IMAGE names an image that is neither here nor pulled.
func majorHost(t *testing.T, h upgradeHost) upgradeHost {
	t.Helper()
	if err := os.Rename(filepath.Join(h.bin, "docker"), filepath.Join(h.bin, "docker-host")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(h.bin, "data", "18"), 0o750); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(h.bin, "dotenv"), filepath.Join(h.compose, ".env"))
	writeFile(t, filepath.Join(h.bin, "new-image"), postgresImage(imagesEnv("new")))
	writeScript(t, filepath.Join(h.bin, "docker"), `d=${0%/*}
for last; do :; done
image=${AIYORI_POSTGRES_IMAGE:-$(sed -n 's/^AIYORI_POSTGRES_IMAGE=//p' "$(cat "$d/dotenv")")}
case $1 in image | pull) image=$last ;; esac
major=18
[ "$image" != "$(cat "$d/new-image")" ] || major=19
# A release before the upgrade does not mount its script.
case "$*" in *upgrade.sh*) grep -q upgrade "$(dirname "$(cat "$d/dotenv")")/compose.yaml" || exit 127 ;; esac
here() { [ -z "${NO_IMAGE:-}" ] || [ "$major" != "$NO_IMAGE" ]; }
case "$*" in
*"compose ps -aq postgres") echo container ;;
"rm -f aiyori-postgres-upgrade") echo removed >>"$d/removed" ;;
"container inspect --format {{range .Config.Env}}"*) echo PG_MAJOR=18 ;;
"container inspect --format {{.Image}} container") echo sha256:ran-before ;;
"image inspect"*"PG_MAJOR"* | "image inspect --format {{range .Config.Env}}"*) here && echo PG_MAJOR=$major ;;
"image inspect "*aiyori-postgres*) here && exec "$d/docker-host" "$@" ;;
"pull -q "*) here ;;
*"up -d --wait postgres" | *"up -d --wait")
	here || exit 1
	[ -n "$(ls "$d/data")" ] || mkdir "$d/data/$major"
	[ -d "$d/data/$major" ] ;;
*"upgrade.sh postgres plan") here || exit 1; [ "$major" = 18 ] || [ ! -d "$d/data/18" ] || [ -d "$d/data/19" ] || echo upgrade ;;
*"upgrade.sh postgres run") [ -z "${MOVE_FAILS:-}" ] && mkdir "$d/data/19" ;;
*"upgrade.sh postgres forget own") rm -rf "$d/data/$major" ;;
*"upgrade.sh postgres forget others") for m in "$d/data"/*; do [ "${m##*/}" = "$major" ] || rm -rf "$m"; done ;;
*) exec "$d/docker-host" "$@" ;;
esac
`)
	return h
}

// majors are those with data on the host.
func (h upgradeHost) majors(t *testing.T) string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(h.bin, "data"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return strings.Join(names, " ")
}

func postgresImage(images string) string {
	for line := range strings.Lines(images) {
		if image, ok := strings.CutPrefix(line, "AIYORI_POSTGRES_IMAGE="); ok {
			return strings.TrimSpace(image)
		}
	}
	return ""
}

const newMajor = "FROM=v0.9.0\nSTOP=v1.0.0\n"

// moving is the call that moves the data, as signalAt takes it.
const moving = "NEW run --name aiyori-postgres-upgrade --rm --no-deps -T --entrypoint /usr/local/bin/upgrade.sh postgres run"

// A release with a new major of PostgreSQL moves the data with nothing
// running, before the new server starts, and keeps the data before: only
// the next release, whose way back is on the new major too, removes it. An
// archived log needs a base backup of the new server.
func TestDeployMovesTheDataToANewPostgreSQL(t *testing.T) {
	t.Parallel()
	h := majorHost(t, upgrade{running: "v0.9.3", upgradeEnv: newMajor}.host(t))
	dotenv := filepath.Join(h.compose, ".env")
	writeFile(t, dotenv, readFile(t, dotenv)+"WAL_ARCHIVE_TO=backup:wal/\n")
	out, err := h.deploy(t, nil, "release", "v1.0.0")
	if err != nil {
		t.Fatalf("release: %v\n%s", err, out)
	}
	calls := composeCalls(t, h.root)
	inOrder(t, calls,
		"stop api work\n", "pg_restore --list", "stop api work postgres\n", "--entrypoint /bin/sh postgres -c",
		"upgrade.sh postgres run\n", "up -d --wait postgres\n")
	if got := h.majors(t); got != "18 19" {
		t.Errorf("data of %q, want of both majors", got)
	}
	if !strings.Contains(out, "base backup of the new PostgreSQL failed") {
		t.Errorf("no base backup was tried (this host has no key for one):\n%s", out)
	}
}

// A move that fails or is cut off, an image that cannot be pulled, or a
// release that fails later goes back to the server before: its images and
// deploy/ first, without the new server's data, then the backup's database.
// What a stopped script leaves running on the data goes before a server
// starts on it.
func TestDeployGoesBackToThePostgreSQLBefore(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		smokeFails bool
		settings   func(t *testing.T) []string
	}{
		"the move fails":           {settings: func(*testing.T) []string { return []string{"MOVE_FAILS=1"} }},
		"the new image is missing": {settings: func(*testing.T) []string { return []string{"NO_IMAGE=19"} }},
		"the session drops":        {settings: func(t *testing.T) []string { return []string{signalAt(t, "HUP", moving)} }},
		"Ctrl-C":                   {settings: func(t *testing.T) []string { return []string{signalAt(t, "INT", moving)} }},
		"the smoke fails":          {smokeFails: true, settings: func(*testing.T) []string { return nil }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := majorHost(t, upgrade{running: "v0.9.3", upgradeEnv: newMajor, smokeFails: c.smokeFails}.host(t))
			out, err := h.deploy(t, c.settings(t), "release", "v1.0.0")
			if err == nil {
				t.Fatalf("the release passed:\n%s", out)
			}
			calls := composeCalls(t, h.root)
			inOrder(t, calls[strings.LastIndex(calls, "upgrade.sh postgres forget others"):],
				"up -d --wait postgres\n", "DROP DATABASE", "pg_restore -U postgres")
			if got := h.majors(t); got != "18" {
				t.Errorf("data of %q, want of 18 alone", got)
			}
			if removed := readFile(t, filepath.Join(h.bin, "removed")); removed == "" {
				t.Error("nothing removed the container that may work on the data")
			}
			h.asBefore(t)
		})
	}
}

// A host that lost power during the move goes on with it when the release
// runs again.
func TestDeployGoesOnWithACutOffMove(t *testing.T) {
	t.Parallel()
	h := majorHost(t, upgrade{running: "v0.9.3", upgradeEnv: newMajor}.host(t))
	out, err := h.deploy(t, []string{signalAt(t, "KILL", moving)}, "release", "v1.0.0")
	if err == nil {
		t.Fatalf("the killed release passed:\n%s", out)
	}
	out, err = h.deploy(t, nil, "release", "v1.0.0")
	if err != nil {
		t.Fatalf("release again: %v\n%s", err, out)
	}
	if got := h.majors(t); got != "18 19" {
		t.Errorf("data of %q, want of both majors", got)
	}
}

// A rollback without the image it goes back to changes nothing and names it.
func TestDeployRollbackNeedsThePostgreSQLBefore(t *testing.T) {
	t.Parallel()
	h := majorHost(t, upgrade{running: "v0.9.3", upgradeEnv: newMajor}.host(t))
	out, err := h.deploy(t, nil, "release", "v1.0.0")
	if err != nil {
		t.Fatalf("release: %v\n%s", err, out)
	}
	out, err = h.deploy(t, []string{"NO_IMAGE=18"}, "rollback", h.backup)
	if err == nil || !strings.Contains(out, postgresImage(imagesEnv("old"))+" is not on this host") {
		t.Errorf("rollback: %v\n%s", err, out)
	}
	if got := h.majors(t); got != "18 19" {
		t.Errorf("data of %q, want of both majors", got)
	}
}

// A restore with a release of another major replaces the data of both.
func TestDeployRestoresIntoANewPostgreSQL(t *testing.T) {
	t.Parallel()
	h := majorHost(t, restoreHost(t, false))
	writeFile(t, filepath.Join(h.compose, "compose.yaml"), "- ./postgres/upgrade.sh:/usr/local/bin/upgrade.sh:ro\n")
	out, err := h.deploy(t, nil, "restore", takenOn(t, "v0.9.3"), "v1.0.0")
	if err != nil {
		t.Fatalf("restore: %v\n%s", err, out)
	}
	if got := h.majors(t); got != "19" {
		t.Errorf("data of %q, want of 19 alone", got)
	}
}

// upgrade.sh plan decides by the data in the volume alone, so that no way
// back leaves the host on data that is not its own.
func TestPostgresUpgradePlan(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		before, own string
		// moved is the record of a move: both majors' data then.
		moved   []string
		want    string
		refused bool
	}{
		"a new host":                                         {},
		"data of the major before":                           {before: "a", want: "upgrade"},
		"already on the new major":                           {own: "b"},
		"moved, not started yet":                             {before: "a", own: "b", moved: []string{"a", "b"}},
		"moved, and running since":                           {before: "a", own: "b2", moved: []string{"a", "b"}},
		"the server before ran again, the new one never did": {before: "a2", own: "b", moved: []string{"a", "b"}, want: "upgrade"},
		"both ran since":                                     {before: "a2", own: "b2", moved: []string{"a", "b"}, refused: true},
		"no record":                                          {before: "a", own: "b", refused: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			base := t.TempDir()
			data(t, filepath.Join(base, "18"), c.before)
			data(t, filepath.Join(base, "19"), c.own)
			if len(c.moved) > 0 {
				writeFile(t, filepath.Join(base, "19", "upgraded-from"), checksum(t, c.moved[0])+checksum(t, c.moved[1]))
			}
			cmd := exec.CommandContext(t.Context(), "sh", "postgres/upgrade.sh", "plan")
			cmd.Env = append(slices.Clone(os.Environ()), "PG_MAJOR=19", "UPGRADE_BASE="+base)
			out, err := cmd.Output()
			if (err != nil) != c.refused || strings.TrimSpace(string(out)) != c.want {
				t.Errorf("plan: %q, %v; want %q, refused %v", out, err, c.want, c.refused)
			}
		})
	}
}

// data is a major's directory whose server left control behind; none when
// empty.
func data(t *testing.T, dir, control string) {
	t.Helper()
	if control == "" {
		return
	}
	writeFile(t, filepath.Join(dir, "docker", "PG_VERSION"), filepath.Base(dir)+"\n")
	writeFile(t, filepath.Join(dir, "docker", "global", "pg_control"), control)
}

func checksum(t *testing.T, content string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "cksum")
	cmd.Stdin = strings.NewReader(content)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}
