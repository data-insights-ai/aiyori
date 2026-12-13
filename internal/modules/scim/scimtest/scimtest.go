// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package scimtest replays recorded request sequences of Okta and
// Microsoft Entra (testdata) against the SCIM endpoint, for the module's
// tests on fakes and the api's on PostgreSQL.
package scimtest

import (
	"embed"
	"encoding/json/v2"
	"reflect"
	"strings"
	"testing"
)

//go:embed testdata/*.json
var sequences embed.FS

// Sequences are the recorded sequences' names.
var Sequences = []string{"okta-users", "okta-groups", "entra-users", "entra-groups"}

// step is one request and what its answer must hold: its status, the
// top-level values of expect, the lengths of the lists in count, none of
// the attributes in absent. save keeps the answer's id under its name,
// which "{name}" in a later path or body stands for.
type step struct {
	Name, Method, Path string
	Body               any `json:"body"`
	Status             int
	Save               string
	Expect             map[string]any
	Count              map[string]int
	Absent             []string
}

// Do sends one request under the endpoint's path (/Users, /Groups/…)
// and returns the status and the body.
type Do func(method, path string, body []byte) (int, []byte)

// Replay sends the sequence name through do and checks each answer.
func Replay(t *testing.T, name string, do Do) {
	t.Helper()
	raw, err := sequences.ReadFile("testdata/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var steps []step
	if err := json.Unmarshal(raw, &steps, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	saved := map[string]string{}
	fill := func(s string) string {
		for k, v := range saved {
			s = strings.ReplaceAll(s, "{"+k+"}", v)
		}
		return s
	}
	for _, s := range steps {
		var body []byte
		if s.Body != nil {
			if body, err = json.Marshal(s.Body); err != nil {
				t.Fatal(err)
			}
			body = []byte(fill(string(body)))
		}
		status, answer := do(s.Method, fill(s.Path), body)
		if status != s.Status {
			t.Fatalf("%s: %s: status %d, want %d: %s", name, s.Name, status, s.Status, answer)
		}
		check(t, name+": "+s.Name, s, answer, fill, saved)
	}
}

func check(t *testing.T, name string, s step, answer []byte, fill func(string) string, saved map[string]string) {
	t.Helper()
	if len(answer) == 0 {
		return
	}
	var got map[string]any
	if err := json.Unmarshal(answer, &got); err != nil {
		t.Fatalf("%s: %v: %s", name, err, answer)
	}
	if s.Save != "" {
		saved[s.Save], _ = got["id"].(string)
	}
	for k, want := range s.Expect {
		if w, ok := want.(string); ok {
			want = fill(w)
		}
		if !reflect.DeepEqual(got[k], want) {
			t.Errorf("%s: %s = %v, want %v", name, k, got[k], want)
		}
	}
	for k, n := range s.Count {
		if list, _ := got[k].([]any); len(list) != n {
			t.Errorf("%s: %s has %d, want %d", name, k, len(list), n)
		}
	}
	for _, k := range s.Absent {
		if _, ok := got[k]; ok {
			t.Errorf("%s: %s is there", name, k)
		}
	}
}
