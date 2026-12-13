// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package loadtest

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity/webauthn/webauthntest"
)

func TestTheStateKeepsThePasskeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "load.json")
	s, err := loadState(path, "https://localhost:8443", 20)
	if err != nil || s.Admin != nil {
		t.Fatalf("a missing file: %v, %+v", err, s)
	}
	key, err := webauthntest.New("https://localhost:8443", "localhost")
	if err != nil {
		t.Fatal(err)
	}
	key.Handle, key.Count = []byte("handle"), 3
	a := &account{Email: emailOf(7), ID: "id", Session: "session"}
	if err := a.keep(key); err != nil {
		t.Fatal(err)
	}
	s.People = append(s.People, a)
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the state holds sessions and keys; its mode is %v (%v)", info.Mode(), err)
	}
	again, err := loadState(path, "https://localhost:8443", 20)
	if err != nil {
		t.Fatal(err)
	}
	back, err := again.People[0].keyOf("https://localhost:8443", "localhost")
	if err != nil || !back.Key.Equal(key.Key) || string(back.Handle) != "handle" || back.Count != 3 || again.People[0].Email != "load-00007@example.org" {
		t.Errorf("the key came back as %+v (%v)", back, err)
	}
	if _, err := loadState(path, "https://localhost:8443", 10); err == nil {
		t.Error("a state of teams of 20 was used for teams of 10")
	}
}

func TestAnInvitationLinksTokenIsAfterTheHash(t *testing.T) {
	if got, err := tokenOf("https://localhost:8443/invite#abc"); err != nil || got != "abc" {
		t.Errorf("tokenOf = %q, %v", got, err)
	}
	for _, link := range []string{"https://localhost:8443/invite", "https://localhost:8443/invite#"} {
		if _, err := tokenOf(link); err == nil {
			t.Errorf("%q gave a token", link)
		}
	}
}

func TestEachStopsAtTheFirstError(t *testing.T) {
	var ran atomic.Int64
	if err := each(t.Context(), 100, 4, func(int) error { ran.Add(1); return nil }); err != nil || ran.Load() != 100 {
		t.Errorf("each ran %d of 100: %v", ran.Load(), err)
	}
	boom := errors.New("boom")
	ran.Store(0)
	err := each(t.Context(), 1000, 1, func(i int) error {
		ran.Add(1)
		if i == 2 {
			return boom
		}
		return nil
	})
	if !errors.Is(err, boom) || ran.Load() > 4 {
		t.Errorf("each went on after an error: ran %d, %v", ran.Load(), err)
	}
}

func TestTheConfigIsChecked(t *testing.T) {
	var out strings.Builder
	cfg, err := Parse(nil, &out)
	if err != nil || cfg.People != 1000 || cfg.Mode != ModeSoak || cfg.Rate != 20 {
		t.Errorf("defaults: %+v, %v", cfg, err)
	}
	for _, args := range [][]string{{"-mode", "spike"}, {"-team", "1"}, {"-large", "2"}, {"-duration", "0s"}} {
		if _, err := Parse(args, &out); err == nil {
			t.Errorf("%v was accepted", args)
		}
	}
}

func TestARunLoadsAnotherMachineOnlyWhenTold(t *testing.T) {
	var out strings.Builder
	for _, args := range [][]string{{"-url", "https://localhost:8443"}, {"-url", "https://127.0.0.1:8443"}, {"-url", "https://[::1]:8443"},
		{"-url", "https://test.example:8443", "-allow-remote", "test.example"}} {
		if _, err := Parse(args, &out); err != nil {
			t.Errorf("%v refused: %v", args, err)
		}
	}
	for _, args := range [][]string{{"-url", "https://chat.example.org"}, {"-url", "https://chat.example", "-allow-remote", "test.example"},
		{"-url", "http://localhost:8443"}, {"-url", "https://localhost.chat.example"}} {
		if _, err := Parse(args, &out); err == nil {
			t.Errorf("%v accepted", args)
		}
	}
}
