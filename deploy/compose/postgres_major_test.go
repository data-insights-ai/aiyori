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

// majorHost is the host of u on PostgreSQL 18, whose release brings 19:
// Docker says so for the images "old" and "new" and for the container that
// ran last. Once the way back removed the new data there is nothing to move:
// the release before knows no upgrade. MOVE_FAILS makes the move of the data fail.
func majorHost(t *testing.T, u upgrade) upgradeHost {
	t.Helper()
	h := u.host(t)
	if err := os.Rename(filepath.Join(h.bin, "docker"), filepath.Join(h.bin, "docker-host")); err != nil {
		t.Fatal(err)
	}
	newImage := postgresImage(imagesEnv("new"))
	writeFile(t, filepath.Join(h.bin, "new-image"), newImage)
	writeScript(t, filepath.Join(h.bin, "docker"), `d=${0%/*}
case "$*" in
*"compose ps -aq postgres") echo container ;;
"container inspect --format {{range .Config.Env}}"*) echo PG_MAJOR=18 ;;
"container inspect --format {{.Image}} container") echo sha256:ran-before ;;
"image inspect --format {{range .Config.Env}}"*"-- $(cat "$d/new-image")") echo PG_MAJOR=19 ;;
"image inspect --format {{range .Config.Env}}"*) echo PG_MAJOR=18 ;;
*"upgrade.sh postgres forget own") : >"$d/back" ;;
*"upgrade.sh postgres plan 18") [ -f "$d/back" ] || echo upgrade ;;
*"upgrade.sh postgres run") [ -z "${MOVE_FAILS:-}" ] ;;
*) exec "$d/docker-host" "$@" ;;
esac
`)
	return h
}

func postgresImage(images string) string {
	for line := range strings.Lines(images) {
		if image, ok := strings.CutPrefix(line, "AIYORI_POSTGRES_IMAGE="); ok {
			return strings.TrimSpace(image)
		}
	}
	return ""
}

// A release with a new major of PostgreSQL moves the data with nothing
// running, before the new server starts, and keeps the data before: only
// the next release, whose way back is on the new major too, removes it. An
// archived log needs a base backup of the new server.
func TestDeployMovesTheDataToANewPostgreSQL(t *testing.T) {
	t.Parallel()
	h := majorHost(t, upgrade{running: "v0.9.3", upgradeEnv: "FROM=v0.9.0\nSTOP=v1.0.0\n"})
	out, err := h.deploy(t, nil, "release", "v1.0.0")
	if err != nil {
		t.Fatalf("release: %v\n%s", err, out)
	}
	calls := composeCalls(t, h.root)
	inOrder(t, calls,
		"stop api work\n", "pg_restore --list", "upgrade.sh postgres plan 18\n",
		"stop api work postgres\n", "--entrypoint /bin/sh postgres -c", "upgrade.sh postgres run\n", "up -d --wait postgres\n")
	if strings.Contains(calls, "forget") {
		t.Errorf("removed data the way back needs:\n%s", calls)
	}
}

// A move that fails, or a release that fails after it, goes back to the
// server before: its images and deploy/ first, without the new server's
// data, then the backup's database.
func TestDeployGoesBackToThePostgreSQLBefore(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		u        upgrade
		settings []string
	}{
		"the move fails":  {upgrade{}, []string{"MOVE_FAILS=1"}},
		"the smoke fails": {upgrade{smokeFails: true}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c.u.running, c.u.upgradeEnv = "v0.9.3", "FROM=v0.9.0\nSTOP=v1.0.0\n"
			h := majorHost(t, c.u)
			out, err := h.deploy(t, c.settings, "release", "v1.0.0")
			if err == nil || !strings.Contains(out, "rolled back; the release before runs again") {
				t.Fatalf("release: %v\n%s", err, out)
			}
			calls := composeCalls(t, h.root)
			inOrder(t, calls[strings.Index(calls, "upgrade.sh postgres run"):],
				"stop api work postgres\n", "upgrade.sh postgres forget own\n", "up -d --wait postgres\n", "DROP DATABASE", "pg_restore -U postgres")
			h.asBefore(t)
		})
	}
}

// upgrade.sh plan decides by the data in the volume and the server that
// ran last, so that neither a way back nor a restore leaves the host on
// data that is not its own.
func TestPostgresUpgradePlan(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		before, own, moved string
		ran                string
		want               string
		refused            bool
	}{
		"a new host":                          {},
		"data of the major before":            {before: "a", ran: "18", want: "upgrade"},
		"a host whose containers are gone":    {before: "a", want: "upgrade"},
		"already on the new major":            {own: "b", ran: "19"},
		"moved, the data before kept":         {before: "a", own: "b", moved: "a", ran: "19"},
		"moved, stopped before the new start": {before: "a", own: "b", moved: "a", ran: "18"},
		"the server before ran again":         {before: "a2", own: "b", moved: "a", ran: "18", want: "upgrade"},
		"restored into the new major":         {before: "a", own: "b", ran: "19"},
		"both ran, and nothing tells":         {before: "a2", own: "b", moved: "a", refused: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			base := t.TempDir()
			data(t, filepath.Join(base, "18"), c.before)
			data(t, filepath.Join(base, "19"), c.own)
			if c.moved != "" {
				writeFile(t, filepath.Join(base, "19", "upgraded-from"), checksum(t, c.moved))
			}
			cmd := exec.CommandContext(t.Context(), "sh", "postgres/upgrade.sh", "plan", c.ran)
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
