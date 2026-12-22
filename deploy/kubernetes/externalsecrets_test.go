// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package kubernetes_test

import (
	"encoding/json/v2"
	"net/url"
	"slices"
	"strings"
	"testing"
	"text/template"
)

// Every Secret a production workload mounts comes from an ExternalSecret
// of the same name, so a Secret renamed in base cannot leave a pod
// waiting for one the store never fills.
func TestEveryMountedSecretHasAnExternalSecret(t *testing.T) {
	t.Parallel()
	objects := render(t, "overlays/production")
	var targets []string
	for _, e := range ofKind(objects, "ExternalSecret") {
		targets = append(targets, e.Spec.Target.Name)
	}
	for _, w := range workloads(t, "overlays/production") {
		for _, v := range w.pod.Volumes {
			if v.Projected == nil {
				continue
			}
			for _, s := range v.Projected.Sources {
				if s.Secret != nil && !slices.Contains(targets, s.Secret.Name) {
					t.Errorf("%s mounts the Secret %s, which no ExternalSecret creates", w.name, s.Secret.Name)
				}
			}
		}
	}
}

// redis-exporter (v1.99) reads REDIS_PASSWORD_FILE as a JSON map from the
// address it scrapes, with REDIS_USER put into it, to the password. The
// ExternalSecret renders that map from the plain password the store
// keeps, which the ACL hashes; a password with JSON's special characters
// stays one string.
func TestRedisExporterPasswordMapIsRenderedFromTheStore(t *testing.T) {
	t.Parallel()
	var file, addr, user string
	for _, w := range workloads(t, "overlays/production") {
		if w.name == "redis-exporter" {
			e := env(w.pod.Containers[0])
			file, addr, user = e["REDIS_PASSWORD_FILE"], e["REDIS_ADDR"], e["REDIS_USER"]
		}
	}
	path, isSecret := strings.CutPrefix(file, "/run/secrets/")
	if !isSecret || addr == "" || user == "" {
		t.Fatalf("redis-exporter: REDIS_PASSWORD_FILE %q, REDIS_ADDR %q, REDIS_USER %q", file, addr, user)
	}
	u, err := url.Parse(addr)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.User(user)
	for _, e := range ofKind(render(t, "overlays/production"), "ExternalSecret") {
		if e.Spec.Target.Name != strings.ReplaceAll(path, "_", "-") {
			continue
		}
		if len(e.Spec.Data) != 1 || e.Spec.Data[0].RemoteRef.Key != "aiyori/redis_exporter_password" {
			t.Fatalf("%s reads %v, want only the store's aiyori/redis_exporter_password", e.Metadata.Name, e.Spec.Data)
		}
		password := `pa"ss\wo}rd`
		got := renderTemplate(t, e.Spec.Target.Template.Data[path], map[string]string{e.Spec.Data[0].SecretKey: password})
		var passwords map[string]string
		err := json.Unmarshal([]byte(got), &passwords)
		if err != nil || len(passwords) != 1 || passwords[u.String()] != password {
			t.Errorf("%s renders %q (%v), want {%q: the password}", path, got, err, u.String())
		}
		return
	}
	t.Errorf("no ExternalSecret creates %s", path)
}

// renderTemplate executes an External Secrets template (engine v2) with
// the two Sprig functions the password map uses, as Sprig defines them.
func renderTemplate(t *testing.T, text string, data map[string]string) string {
	t.Helper()
	funcs := template.FuncMap{
		"dict": func(pairs ...any) map[string]any {
			out := map[string]any{}
			for i := 0; i+1 < len(pairs); i += 2 {
				out[pairs[i].(string)] = pairs[i+1]
			}
			return out
		},
		"toJson": func(v any) string {
			out, _ := json.Marshal(v)
			return string(out)
		},
	}
	tmpl, err := template.New("data").Funcs(funcs).Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	err = tmpl.Execute(&out, data)
	if err != nil {
		t.Fatal(err)
	}
	return out.String()
}
