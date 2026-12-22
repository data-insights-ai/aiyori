// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"archive/tar"
	"compress/gzip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A deploy/ archive is unpacked over the host's tree only when it holds
// regular files and directories under deploy/, none in a host's .state
// or .env. Each archive also holds deploy/NEW, which must not appear.
func TestDeployUnpacksOnlyADeployTree(t *testing.T) {
	t.Parallel()
	file := func(name string) tar.Header { return tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o600} }
	for name, member := range map[string]tar.Header{
		"a member outside deploy/": file("etc/cron.d/x"),
		"a .. step":                file("deploy/../x"),
		"an absolute path":         file("/deploy/x"),
		"a host's .state":          file("deploy/compose/.state/secrets/x"),
		"a host's .env":            file("deploy/compose/.env"),
		"an empty step to .env":    file("deploy//compose/.env"),
		"a . step to .env":         file("deploy/compose/./.env"),
		"an empty step to .state":  file("deploy//compose/.state/secrets/x"),
		"a leading ./":             file("./deploy/x"),
		"a symlink":                {Name: "deploy/compose/link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd", Mode: 0o777},
		"a hardlink":               {Name: "deploy/compose/hard", Typeflag: tar.TypeLink, Linkname: "deploy/NEW", Mode: 0o600},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root, host := newHost(t, "OLD")
			env := "PUBLIC_HOST=chat.example.org\n" + imagesEnv("new")
			writeFile(t, filepath.Join(host, ".env"), env)
			backup := filepath.Join(root, "backup")
			writeFile(t, filepath.Join(backup, "images.env.previous"), imagesEnv("old"))
			writeArchive(t, filepath.Join(backup, "deploy.previous.tar.gz"), file("deploy/NEW"), member)

			cmd := exec.CommandContext(t.Context(), filepath.Join(host, "deploy.sh"), "rollback", backup)
			cmd.Env = hostEnv(releaseShims(t, "", nil))
			out, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(out), "refused") {
				t.Fatalf("accepted:\n%s", out)
			}
			if _, err := os.Stat(filepath.Join(root, "deploy", "NEW")); err == nil {
				t.Error("unpacked the archive")
			}
			assertFile(t, filepath.Join(host, ".env"), env)
		})
	}
}

// writeArchive writes a tar.gz of the members, each regular file holding
// its own name.
func writeArchive(t *testing.T, path string, members ...tar.Header) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := gzip.NewWriter(f)
	tw := tar.NewWriter(zw)
	for _, h := range members {
		body := ""
		if h.Typeflag == tar.TypeReg {
			body = h.Name
			h.Size = int64(len(body))
		}
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []interface{ Close() error }{tw, zw, f} {
		if err := c.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// A directory in deploy/ the operator cannot read (one root left after a
// sudo run) does not fail the unpack after the release's backup: taking
// the group's write bit is best effort, its failure named, and the
// rollback completes.
func TestDeployUnpacksPastAnUnreadableDirectory(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root reads every directory")
	}
	root, host := newHost(t, "OLD")
	writeFile(t, filepath.Join(host, ".env"), "PUBLIC_HOST=chat.example.org\n"+imagesEnv("new"))
	backup := filepath.Join(root, "backup")
	writeFile(t, filepath.Join(backup, "images.env.previous"), imagesEnv("old"))
	writeArchive(t, filepath.Join(backup, "deploy.previous.tar.gz"), tar.Header{Name: "deploy/NEW", Typeflag: tar.TypeReg, Mode: 0o664})
	locked := filepath.Join(root, "deploy", "locked")
	if err := os.Mkdir(locked, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })

	cmd := exec.CommandContext(t.Context(), filepath.Join(host, "deploy.sh"), "rollback", backup)
	cmd.Env = hostEnv(releaseShims(t, "", nil))
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "could not take the group's write bit everywhere") {
		t.Fatalf("rollback: %v\n%s", err, out)
	}
	assertFile(t, filepath.Join(root, "deploy", "NEW"), "deploy/NEW")
}
