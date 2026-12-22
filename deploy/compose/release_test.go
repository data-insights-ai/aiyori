// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	testRepository = "o/aiyori"
	testIssuer     = "https://token.actions.githubusercontent.com"
)

// testDump is a backup's database dump in the tests, larger than any
// pipe's buffer: a step that stops reading a dump before its end then
// fails every time, not only on a busy machine.
var testDump = strings.Repeat("\x00", 1<<20)

// certificate is what the cosign shim accepts a blob for: the release
// workflow's certificate for a push of tag at commit sha.
func certificate(tag, sha string) string {
	return testIssuer + " https://github.com/" + testRepository + "/.github/workflows/release.yml@refs/tags/" + tag +
		" push refs/tags/" + tag + " " + testRepository + " " + sha
}

// A host trusts a release as a commit on main, built by the release
// workflow from its tag (docs/adr/0028-release-trust.md): the tag's
// commit on origin/main, and images.env and the deploy/ bundle with the
// workflow's certificate for a push of that tag at that commit, checked
// before either is read.
func TestDeployVerifyTrustsOnlyAReleaseOfMain(t *testing.T) {
	origin, sha := originRepo(t)
	good := imagesEnv("new")
	signed := func(tag, cert string) map[string]string { return releaseFiles(tag, good, cert) }
	for name, c := range map[string]struct {
		tag   string
		files map[string]string
		want  string
	}{
		"a release of main": {"v1.0.0", signed("v1.0.0", certificate("v1.0.0", sha["a"])), "verified: v1.0.0"},
		"a bundle of another workflow ref": {"v1.0.0",
			withFile(signed("v1.0.0", certificate("v1.0.0", sha["a"])), "deploy-v1.0.0.tar.gz.sigstore.json", certificate("v9.9.9", sha["a"])),
			"deploy-v1.0.0.tar.gz of v1.0.0 is not signed by the release workflow"},
		"a commit not on main":      {"v1.0.1", signed("v1.0.1", certificate("v1.0.1", sha["b"])), "is not on main"},
		"a tag moved since signing": {"v1.0.2", signed("v1.0.2", certificate("v1.0.2", sha["c"])), "images.env of v1.0.2 is not signed by the release workflow"},
		"an unsigned bundle": {"v1.0.0",
			withFile(signed("v1.0.0", certificate("v1.0.0", sha["a"])), "deploy-v1.0.0.tar.gz.sigstore.json", ""),
			"has no signed deploy-v1.0.0.tar.gz"},
		"a crafted, unsigned images.env": {"v1.0.0",
			withFile(withFile(signed("v1.0.0", certificate("v1.0.0", sha["a"])), "images.env", "AIYORI_IMAGE=$(touch /tmp/x)\n"), "images.env.sigstore.json", ""),
			"has no signed images.env"},
		"a release without a signed bundle": {"v1.0.0", map[string]string{"images.env": good}, "has no signed images.env"},
	} {
		t.Run(name, func(t *testing.T) {
			_, host := newHost(t, "OLD")
			bin := releaseShims(t, origin, map[string]map[string]string{c.tag: c.files})
			cmd := exec.CommandContext(t.Context(), filepath.Join(host, "deploy.sh"), "verify", c.tag, t.TempDir())
			// With a token, which the curl shim takes only on stdin; release
			// and upgrade run without one.
			cmd.Env = append(hostEnv(bin), "GH_TOKEN=read-only")
			out, err := cmd.CombinedOutput()
			if (err == nil) != strings.HasPrefix(c.want, "verified") || !strings.Contains(string(out), c.want) {
				t.Fatalf("err %v, want %q:\n%s", err, c.want, out)
			}
			if err != nil && strings.Contains(string(out), "refused, a line") {
				t.Errorf("read images.env before its signature:\n%s", out)
			}
		})
	}
}

// release puts the bundle's deploy/ and the new images on the host and
// keeps what ran before; rollback puts that back, also with a wait of the
// smoke test that a release before 0.4.2 took and this one refuses: the
// way back warns and uses the default instead of leaving the host half
// upgraded.
func TestDeployReleaseAndRollBack(t *testing.T) {
	for name, waits := range map[string][]string{
		"with valid waits":     nil,
		"with an invalid wait": {"SMOKE_TLS_WAIT=1m", "SMOKE_SCRAPE_WAIT=08"},
	} {
		t.Run(name, func(t *testing.T) { releaseAndRollBack(t, waits) })
	}
}

func releaseAndRollBack(t *testing.T, waits []string) {
	t.Helper()
	origin, sha := originRepo(t)
	root, host := newHost(t, "OLD")
	writeFile(t, filepath.Join(host, ".env"), "PUBLIC_HOST=chat.example.org\n"+imagesEnv("old"))
	writeFile(t, filepath.Join(host, ".state", "keep"), "secret")

	src := t.TempDir()
	hostTree(t, filepath.Join(src, "deploy", "compose"), "NEW")
	bundle := filepath.Join(t.TempDir(), "bundle.tar.gz")
	run(t, src, "tar", "-czf", bundle, "deploy")
	data, err := os.ReadFile(bundle)
	if err != nil {
		t.Fatal(err)
	}
	files := releaseFiles("v1.0.0", imagesEnv("new"), certificate("v1.0.0", sha["a"]))
	files["deploy-v1.0.0.tar.gz"] = string(data)
	bin := releaseShims(t, origin, map[string]map[string]string{"v1.0.0": files})
	backup := filepath.Join(root, "backup")

	cmd := exec.CommandContext(t.Context(), filepath.Join(host, "deploy.sh"), "release", "v1.0.0")
	// With flock (Linux), a nested deploy.sh, backup.sh or schedule.sh that
	// waited for its own caller's lock would fail at once.
	cmd.Env = append(hostEnv(bin), "BACKUP_DIR="+backup, "AIYORI_LOCK_WAIT=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("release: %v\n%s", err, out)
	}
	assertFile(t, filepath.Join(root, "deploy", "NEW"), "NEW")
	assertFile(t, filepath.Join(host, ".env"), "PUBLIC_HOST=chat.example.org\n"+imagesEnv("new"))
	assertFile(t, filepath.Join(host, ".state", "keep"), "secret")
	assertFile(t, filepath.Join(backup, "images.env.previous"), imagesEnv("old"))
	startedBy(t, root, "NEW")
	scheduled(t, bin, host)

	if err := os.Remove(filepath.Join(root, "deploy", "OLD")); err != nil {
		t.Fatal(err)
	}
	cmd = exec.CommandContext(t.Context(), filepath.Join(host, "deploy.sh"), "rollback", backup)
	cmd.Env = append(hostEnv(bin), waits...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("rollback: %v\n%s", err, out)
	}
	if warned := strings.Contains(string(out), "the rollback uses its default"); warned != (waits != nil) {
		t.Errorf("warned of the waits %v, want %v:\n%s", warned, waits != nil, out)
	}
	assertFile(t, filepath.Join(root, "deploy", "OLD"), "OLD")
	startedBy(t, root, "OLD")
	assertFile(t, filepath.Join(host, ".env"), "PUBLIC_HOST=chat.example.org\n"+imagesEnv("old"))
	assertFile(t, filepath.Join(host, ".state", "keep"), "secret")
	scheduled(t, bin, host)
}

// scheduled checks that the caller's crontab (the shim's) holds the
// schedule of the host's deploy/compose once: the daily backup and the
// monthly audit.
func scheduled(t *testing.T, bin, host string) {
	t.Helper()
	tab, err := os.ReadFile(filepath.Join(bin, "crontabs", "self"))
	if err != nil {
		t.Fatalf("no crontab: %v", err)
	}
	got := string(tab)
	// The schedule names the physical path, without a symlink in it.
	host = physical(t, host)
	if strings.Count(got, "# BEGIN aiyori schedule") != 1 || strings.Count(got, host+"/schedule.sh run backup") != 1 ||
		strings.Count(got, host+"/schedule.sh run audit") != 1 {
		t.Errorf("crontab:\n%s\nwant one schedule of %s", got, host)
	}
}

func physical(t *testing.T, path string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

// startedBy checks that only the deploy/ of release name ran Compose since
// the last check, and starts the record over.
func startedBy(t *testing.T, root, name string) {
	t.Helper()
	path := filepath.Join(root, "composed-by")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(b)) {
		if line != name+"\n" {
			t.Errorf("Compose ran from %q, want only %s", strings.TrimSpace(line), name)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

func imagesEnv(tag string) string {
	digest := "@sha256:" + strings.Repeat(map[string]string{"old": "0", "new": "1"}[tag], 64)
	return "AIYORI_IMAGE=ghcr.io/o/aiyori" + digest + "\nAIYORI_WEB_IMAGE=ghcr.io/o/aiyori-web" + digest +
		"\nAIYORI_POSTGRES_IMAGE=ghcr.io/o/aiyori-postgres" + digest + "\n"
}

// releaseFiles are a release's assets; a .sigstore.json holds the
// identity the cosign shim accepts it for, and is left out when empty.
func releaseFiles(tag, images, identity string) map[string]string {
	return map[string]string{
		"images.env": images, "images.env.sigstore.json": identity,
		"deploy-" + tag + ".tar.gz": "bundle", "deploy-" + tag + ".tar.gz.sigstore.json": identity,
	}
}

func withFile(files map[string]string, name, content string) map[string]string {
	files[name] = content
	return files
}

// releaseShims are the tools a host has: cosign, naming itself
// COSIGN_VERSION (v3.0.2 when unset) and accepting a blob whose bundle
// holds the certificate asked for and every image; openssl for
// secrets.sh; curl, answering GitHub's API about the tags and main of
// the git repository origin, serving each tag's assets and, for the smoke
// test, failing the handshake (TLS_CODE 35) or the certificate
// check (60, the default) as often as the file TLS_FAILS counts (or
// always), failing once while the file SMOKE_FAILS exists (and then
// setting TLS_FAILS to TLS_FAILS_AFTER),
// leaving out the Content-Security-Policy with NO_CSP and writing its
// arguments and the CAs it trusts to CURL_LOG; sleep, which returns at
// once and writes its seconds to SLEEP_LOG; docker, which writes
// its arguments to DOCKER_LOG, prints CADDY-CA as Caddy's local CA and a
// head for audit-verify, an image's ID from its digest, AUDIT_ENTRIES (t or
// f) for whether the database has audit entries, keeps in ATTACHMENTS what a
// container unpacks into the volume, reads a dump to its end for a restoring
// pg_restore and only its start for pg_restore --list, as the real one
// does from a pipe, and answers Prometheus that every target was
// scraped and the one TARGET_DOWN names is down; and sha256sum, which
// fails with SUMS_FAIL.
func releaseShims(t *testing.T, origin string, releases map[string]map[string]string) string {
	t.Helper()
	assets := t.TempDir()
	for tag, files := range releases {
		for name, content := range files {
			if content != "" {
				writeFile(t, filepath.Join(assets, tag, name), content)
			}
		}
	}
	bin := t.TempDir()
	writeScript(t, filepath.Join(bin, "cosign"), `[ "$1" != version ] || { echo "GitVersion:    ${COSIGN_VERSION-v3.0.2}"; exit; }
[ "$1" = verify-blob ] || exit 0
while [ $# -gt 1 ]; do
	case $1 in
	--bundle) b=$2 ;; --certificate-identity) i=$2 ;; --certificate-oidc-issuer) o=$2 ;;
	--certificate-github-workflow-trigger) tr=$2 ;; --certificate-github-workflow-ref) rf=$2 ;;
	--certificate-github-workflow-repository) rp=$2 ;; --certificate-github-workflow-sha) s=$2 ;;
	esac
	shift
done
[ -f "$b" ] && [ -n "$s" ] && [ "$(cat "$b")" = "$o $i $tr $rf $rp $s" ]
`)
	// age decrypts nothing: the identity given is never the right one.
	writeScript(t, filepath.Join(bin, "age"), "exit 1\n")
	writeScript(t, filepath.Join(bin, "openssl"), `case $1 in
rand) echo 0000000000000000000000000000000000000000000000000000000000000000 ;;
dgst) cat >/dev/null; echo "00 *stdin" ;;
*) while [ $# -gt 1 ]; do [ "$1" = -out ] && echo key >"$2"; shift; done ;;
esac
`)
	writeScript(t, filepath.Join(bin, "curl"), curlShim(origin, assets))
	// sleep only counts: a wait in deploy.sh takes no time in a test.
	writeScript(t, filepath.Join(bin, "sleep"), `[ -z "$SLEEP_LOG" ] || echo "$1" >>"$SLEEP_LOG"
`)
	hostShims(t, bin)
	return bin
}

// hostShims writes releaseShims' docker and sha256sum into bin, and a
// crontab that keeps each user's table in bin/crontabs (the caller's as
// "self"), so no test touches the crontab of the person running it.
func hostShims(t *testing.T, bin string) {
	t.Helper()
	writeScript(t, filepath.Join(bin, "crontab"), `d='`+filepath.Join(bin, "crontabs")+`'
mkdir -p "$d"
u=self
[ "$1" != -u ] || { u=$2; shift 2; }
case $1 in
-l) [ -z "${CRONTAB_FAIL:-}" ] || { echo "crontab: $CRONTAB_FAIL" >&2; exit 1; }
	[ -f "$d/$u" ] || { echo "no crontab for $u" >&2; exit 1; }; cat "$d/$u" ;;
-) cat >"$d/$u" ;;
*) exit 2 ;;
esac
`)
	writeScript(t, filepath.Join(bin, "sha256sum"), `[ -z "$SUMS_FAIL" ]
`)
	writeScript(t, filepath.Join(bin, "docker"), `[ -z "$DOCKER_LOG" ] || echo "$*" >>"$DOCKER_LOG"
case "$*" in
*"exec -T web cat /data/caddy/pki/authorities/local/root.crt") echo CADDY-CA ;;
*"exec -T postgres pg_restore --list") head -c 5 >/dev/null ;;
*"exec -T postgres pg_restore -U "*) cat >/dev/null ;;
*"api audit-verify"*) echo 7:docker:ab01:1 ;;
*" config") printf 'services:\n  postgres:\n    image: aiyori-postgres\n' ;;
*"SELECT EXISTS (SELECT 1 FROM audit."*) echo "${AUDIT_ENTRIES:-}" ;;
"run --rm -i "*) cat >"${ATTACHMENTS:-/dev/null}" ;;
*"image inspect --format {{.Id}} -- "*) for a; do :; done; echo "sha256:${a##*@sha256:}" ;;
*"image inspect"*) echo "${IMAGE_VERSION:-}" ;;
*"network inspect"*) printf "%b" "${NETWORK_MEMBERS:-}" ;;
*"info --format"*) echo "${DOCKER_CPUS:-}" ;;
*"promtool query instant http://127.0.0.1:9090 count(up"*) echo "{} => 6 @[1]" ;;
*"promtool query instant http://127.0.0.1:9090 up"*" == 0") [ -z "$TARGET_DOWN" ] || echo "up{job=\"$TARGET_DOWN\"} => 0 @[1]" ;;
esac
`)
}

// hostEnv is the caller's environment without GH_TOKEN, which a
// developer's shell often exports for gh: the tests choose the token
// path themselves, so both paths are covered on every machine.
func hostEnv(bin string) []string {
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "GH_TOKEN=") })
	// A schedule a test installs never reaches the system's systemd.
	return append(env, "PATH="+bin+":/usr/bin:/bin", "AIYORI_REPOSITORY="+testRepository, "COPYFILE_DISABLE=1",
		"AIYORI_SYSTEMD_UNITS="+filepath.Join(bin, "units"), "AIYORI_SYSTEMD_RUN="+filepath.Join(bin, "no-systemd"))
}

// originRepo is a repository whose main holds the commits a and c; v1.0.0
// and v1.0.2 point at a, v1.0.1 at b on a branch beside main.
func originRepo(t *testing.T) (string, map[string]string) {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) string {
		return strings.TrimSpace(run(t, dir, "git", append([]string{"-c", "user.name=Ada", "-c", "user.email=ada@example.org"}, args...)...))
	}
	sha := map[string]string{}
	commit := func(name string) {
		git("commit", "-q", "--allow-empty", "-m", name)
		sha[name] = git("rev-parse", "HEAD")
	}
	git("init", "-q", "-b", "main")
	commit("a")
	for _, tag := range []string{"v1.0.0", "v1.0.2", "v1.0.0-beta.1", "v1.0.0-beta.2", "v1.0.0-rc.1", "v1.0.0-rc.2", "v1.0.1-rc.1"} {
		git("tag", "-a", tag, "-m", tag)
	}
	git("checkout", "-q", "-b", "side")
	commit("b")
	git("tag", "-a", "v1.0.1", "-m", "v1.0.1")
	git("checkout", "-q", "main")
	commit("c")
	return dir, sha
}

// newHost is a host as a release bundle leaves it, a directory with a
// deploy/ tree named name and no git checkout; it returns the directory
// and its deploy/compose.
func newHost(t *testing.T, name string) (string, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "aiyori")
	host := filepath.Join(root, "deploy", "compose")
	hostTree(t, host, name)
	return root, host
}

// hostTree is a deploy/ of one release: this deploy.sh, this compose.sh
// whose compose() writes the release's name to composed-by, fails
// audit-verify with the anchor AUDIT_REFUSES (any when "all") after
// printing a line, and, at the call the file SIGNAL_AT holds ("<signal> <call>"), once
// sends that signal to its process group, as a terminal does, a backup.sh
// and a secrets.sh that only make their directories, this schedule.sh,
// and a file naming it. The backup holds the kept audit head, as
// backup.sh writes it, unless BACKUP_OF_050 is set.
func hostTree(t *testing.T, compose, name string) {
	t.Helper()
	script, err := os.ReadFile("deploy.sh")
	if err != nil {
		t.Fatal(err)
	}
	writeScript(t, filepath.Join(compose, "deploy.sh"), strings.TrimPrefix(string(script), "#!/bin/sh\n"))
	shared, err := os.ReadFile("compose.sh")
	if err != nil {
		t.Fatal(err)
	}
	// Its compose() names the tree it came from, so a test sees which
	// release started the stack, logs each call, and answers as the docker
	// shim does.
	writeFile(t, filepath.Join(compose, "compose.sh"), string(shared)+`compose() {
	echo `+name+` >>"$here/../../composed-by"
	echo "${compose_timeout:+timeout $compose_timeout }$*" >>"$here/../../compose-calls"
	if [ -s "${SIGNAL_AT:-}" ] && [ "$(cut -d' ' -f2- "$SIGNAL_AT")" = "`+name+` $*" ]; then
		signal=$(cut -d' ' -f1 "$SIGNAL_AT")
		: >"$SIGNAL_AT"
		kill -s "$signal" 0
	fi
	case "$*" in
	*"api audit-verify"*)
		printf '%s\n' "${AUDIT_PRINTS:-7:`+name+`:ab01:1}"
		case "${AUDIT_REFUSES:-none}" in all) return 1 ;; esac
		case "$*" in *"-anchor ${AUDIT_REFUSES:-none}") return 1 ;; esac ;;
	*close-anonymous-polls*) [ -z "${CLOSE_FAILS:-}" ] ;;
	*) docker compose "$@" ;;
	esac
}
`)
	upgrade, err := os.ReadFile("../upgrade.sh")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(compose, "..", "upgrade.sh"), string(upgrade))
	writeScript(t, filepath.Join(compose, "backup.sh"),
		"[ -z \"${BACKUP_FAILS:-}\" ] && mkdir -p \"$1\" && head -c "+strconv.Itoa(len(testDump))+
			" /dev/zero >\"$1/database.dump${BACKUP_SEALED:+.age}\" && : >\"$1/SHA256SUMS\"\n"+
			"head=$(dirname \"$0\")/.state/audit-head\n[ -n \"${BACKUP_OF_050:-}\" ] || [ ! -s \"$head\" ] || cp \"$head\" \"$1/audit-head\"\n")
	writeScript(t, filepath.Join(compose, "secrets.sh"), "mkdir -p \"$1/secrets\" && touch \"$1/secrets/redis_users_acl\"\n")
	schedule, err := os.ReadFile("schedule.sh")
	if err != nil {
		t.Fatal(err)
	}
	writeScript(t, filepath.Join(compose, "schedule.sh"), string(schedule))
	writeFile(t, filepath.Join(compose, "..", name), name)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func assertFile(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Errorf("%s: %q, %v; want %q", path, got, err, want)
	}
}

func writeScript(t *testing.T, path, body string) {
	t.Helper()
	if !strings.HasPrefix(body, "#!") {
		body = "#!/bin/sh\n" + body
	}
	writeFile(t, path, body)
	if err := os.Chmod(path, 0o700); err != nil {
		t.Fatal(err)
	}
}

func run(t *testing.T, dir, name string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "COPYFILE_DISABLE=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
	}
	return string(out)
}

// curlShim is releaseShims' curl: GitHub's API from the git repository
// origin, release assets from assets, and the smoke test's calls.
func curlShim(origin, assets string) string {
	return `origin='` + origin + `'
for url; do :; done
case $url in
https://api.github.com/repos/*)
	# The real curl reads stdin only for -H @-; a pipe it leaves unread
	# can fail its writer on SIGPIPE, so the shim refuses one.
	case " $* " in
	*" -H @- "*) grep -q '^Authorization: Bearer .' || exit 2 ;;
	*) [ ! -p /dev/stdin ] || { echo "curl: stdin is a pipe that -H @- does not read" >&2; exit 2; } ;;
	esac
	g() { git -C "$origin" "$@"; }
	case $url in
	*/git/ref/tags/*) o=$(g rev-parse -q --verify "refs/tags/${url##*/}") || exit 22; echo "{\"object\":{\"type\":\"$(g cat-file -t "$o")\",\"sha\":\"$o\"}}" ;;
	*/git/tags/*) echo "{\"object\":{\"type\":\"commit\",\"sha\":\"$(g rev-parse "${url##*/}^{commit}")\"}}" ;;
	*/git/ref/heads/main) echo "{\"object\":{\"sha\":\"$(g rev-parse refs/heads/main)\"}}" ;;
	*/compare/*)
		r=${url##*/}; b=${r%...*}; h=${r#*...}
		if [ "$b" = "$h" ]; then s=identical; elif g merge-base --is-ancestor "$b" "$h"; then s=ahead; else s=diverged; fi
		echo "{\"status\":\"$s\"}" ;;
	*) exit 22 ;;
	esac
	exit ;;
https://github.com/*/releases/download/*)
	while [ $# -gt 1 ]; do [ "$1" = -o ] && out=$2; shift; done
	f="` + assets + `/$(basename "$(dirname "$url")")/${url##*/}"
	[ -f "$f" ] || exit 22
	cp "$f" "$out"
	exit ;;
esac
if [ -n "$TLS_FAILS" ] && n=$(cat "$TLS_FAILS") && [ "$n" != 0 ]; then
	[ "$n" = always ] || echo $((n - 1)) >"$TLS_FAILS"
	case ${TLS_CODE:-60} in
	35) echo "curl: (35) TLS connect error: tlsv1 alert internal error" >&2 ;;
	*) echo "curl: (60) SSL certificate problem: self-signed certificate" >&2 ;;
	esac
	exit "${TLS_CODE:-60}"
fi
if [ -n "$SMOKE_FAILS" ] && [ -e "$SMOKE_FAILS" ]; then
	rm "$SMOKE_FAILS"
	[ -z "$TLS_FAILS_AFTER" ] || echo "$TLS_FAILS_AFTER" >"$TLS_FAILS"
	exit 22
fi
if [ -n "$CURL_LOG" ]; then
	echo "$*" >>"$CURL_LOG"
	while [ $# -gt 1 ]; do [ "$1" = --cacert ] && echo "ca: $(cat "$2")" >>"$CURL_LOG"; shift; done
fi
[ -n "$NO_CSP" ] || echo "content-security-policy: default-src 'self'; script-src 'self' 'sha256-x'; require-trusted-types-for 'script'"
`
}

// A release whose secrets.sh writes another Redis ACL (a login granted new
// keys) recreates Redis from its own start, which reads the ACL only when
// it starts: an existing host gets the new rights from `deploy.sh release`
// alone. One that leaves the ACL as it was recreates nothing.
func TestDeployReleaseRestartsRedisOnANewACL(t *testing.T) {
	for name, rules := range map[string]string{"a new ACL": "user work on ~new:*", "the same ACL": "user work on ~old:*"} {
		t.Run(name, func(t *testing.T) {
			origin, sha := originRepo(t)
			root, host := newHost(t, "OLD")
			writeFile(t, filepath.Join(host, ".env"), "PUBLIC_HOST=chat.example.org\n"+imagesEnv("old"))
			writeFile(t, filepath.Join(host, ".state", "secrets", "redis_users_acl"), "user work on ~old:*\n")
			src := t.TempDir()
			compose := filepath.Join(src, "deploy", "compose")
			hostTree(t, compose, "NEW")
			writeScript(t, filepath.Join(compose, "secrets.sh"), "mkdir -p \"$1/secrets\" && echo '"+rules+"' >\"$1/secrets/redis_users_acl\"\n")
			bundle := filepath.Join(t.TempDir(), "bundle.tar.gz")
			run(t, src, "tar", "-czf", bundle, "deploy")
			data, err := os.ReadFile(bundle)
			if err != nil {
				t.Fatal(err)
			}
			files := releaseFiles("v1.0.0", imagesEnv("new"), certificate("v1.0.0", sha["a"]))
			files["deploy-v1.0.0.tar.gz"] = string(data)
			bin := releaseShims(t, origin, map[string]map[string]string{"v1.0.0": files})
			cmd := exec.CommandContext(t.Context(), filepath.Join(host, "deploy.sh"), "release", "v1.0.0")
			cmd.Env = append(hostEnv(bin), "BACKUP_DIR="+filepath.Join(root, "backup"), "AIYORI_LOCK_WAIT=0")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("release: %v\n%s", err, out)
			}
			calls, err := os.ReadFile(filepath.Join(root, "compose-calls"))
			if err != nil {
				t.Fatal(err)
			}
			recreated := strings.Contains(string(calls), "up -d --force-recreate --wait redis")
			if want := name == "a new ACL"; recreated != want {
				t.Errorf("Redis recreated %v, want %v; Compose calls:\n%s", recreated, want, calls)
			}
		})
	}
}
