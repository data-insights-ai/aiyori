// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"encoding/json/v2"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// redis-exporter (v1.99) reads REDIS_PASSWORD_FILE as a JSON map from the
// address it scrapes, with REDIS_USER put into it, to the password; a
// plain password stops it at start. secrets.sh derives that map from
// redis_exporter_password, the password the ACL hashes, escaped for JSON.
func TestRedisExporterReadsItsPasswordMap(t *testing.T) {
	t.Parallel()
	exporter := load(t).Services["redis-exporter"]
	file, _ := exporter.Environment["REDIS_PASSWORD_FILE"].(string)
	addr, _ := exporter.Environment["REDIS_ADDR"].(string)
	user, _ := exporter.Environment["REDIS_USER"].(string)
	secret, isSecret := strings.CutPrefix(file, "/run/secrets/")
	if !isSecret || addr == "" || user == "" {
		t.Fatalf("redis-exporter: REDIS_PASSWORD_FILE %q, REDIS_ADDR %q, REDIS_USER %q", file, addr, user)
	}
	key := exporterLookup(t, addr, user)
	for name, password := range map[string]string{
		"generated":       strings.Repeat("0a", 32),
		"written by hand": `pa"ss\wo}rd`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			state := t.TempDir()
			writeFile(t, filepath.Join(state, "secrets", "redis_exporter_password"), password)
			out, err := runSecrets(t, state)
			if err != nil {
				t.Fatalf("secrets.sh: %v\n%s", err, out)
			}
			data, err := os.ReadFile(filepath.Join(state, "secrets", secret))
			if err != nil {
				t.Fatal(err)
			}
			var passwords map[string]string
			err = json.Unmarshal(data, &passwords)
			if err != nil || len(passwords) != 1 || passwords[key] != password {
				t.Errorf("%s is %q (%v), want {%q: the password}", secret, data, err, key)
			}
		})
	}
}

// A password with a control character cannot be written into the map
// safely: secrets.sh stops instead of writing a file the exporter refuses.
func TestSecretsRefusesAnExporterPasswordWithAControlCharacter(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	writeFile(t, filepath.Join(state, "secrets", "redis_exporter_password"), "pass\nword")
	out, err := runSecrets(t, state)
	if err == nil || !strings.Contains(string(out), "printable ASCII") {
		t.Errorf("secrets.sh: %v\n%s; want a refusal", err, out)
	}
}

// exporterLookup is the key redis_exporter looks the password up under
// (exporter/redis.go, lookupPasswordInPasswordMap): the address with the
// user and no password.
func exporterLookup(t *testing.T, addr, user string) string {
	t.Helper()
	u, err := url.Parse(addr)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.User(user)
	return u.String()
}

// runSecrets runs secrets.sh on the state directory with the release
// tests' openssl, so no key is generated for real.
func runSecrets(t *testing.T, state string) ([]byte, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "./secrets.sh", state)
	cmd.Env = hostEnv(releaseShims(t, "", nil))
	return cmd.CombinedOutput()
}
