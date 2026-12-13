// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package switches

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// A part is off with its module, SWITCHED_OFF holds a switch off whatever
// the database says, and names no module declares, or a module that is
// always on, are refused there.
func TestAPartFollowsItsModuleAndTheOperatorOverrides(t *testing.T) {
	list := []module.Module{{Name: "gifs"}, {Name: "assistant", Switches: []string{"runs", "sandboxes"}}, {Name: "holds", AlwaysOn: true}}
	for _, typo := range []string{"assistent", "holds"} {
		if _, err := NewSet(nil, list, []string{typo}, nil); err == nil {
			t.Errorf("SWITCHED_OFF=%s is accepted", typo)
		}
	}
	s, err := NewSet(nil, list, []string{"assistant.sandboxes"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.off = map[string]bool{"assistant": true}
	for name, want := range map[string]bool{"gifs": true, "assistant": false, "assistant.runs": false, "unknown": true} {
		if got := s.On(name); got != want {
			t.Errorf("%s on: %v", name, got)
		}
	}
	s.off = map[string]bool{}
	if !s.On("assistant.runs") || s.On("assistant.sandboxes") {
		t.Error("with the module on, a part follows its own switch and the operator's")
	}
}

// A switched-off module's operations are refused before their handler
// runs; the core's and other modules' are answered.
func TestASwitchedOffModulesOperationsAreRefused(t *testing.T) {
	owners, err := Operations([]module.Built{{Name: "gifs", API: api.GifsPart{}}})
	if err != nil || owners["SearchGifs"] != "gifs" {
		t.Fatalf("owners %v, %v", owners, err)
	}
	s, err := NewSet(nil, []module.Module{{Name: "gifs"}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.off = map[string]bool{"gifs": true}
	ran := false
	handler := func(context.Context, http.ResponseWriter, *http.Request, any) (any, error) {
		ran = true
		return nil, nil
	}
	gate := Middleware(s, owners)
	_, err = gate(handler, "SearchGifs")(t.Context(), nil, nil, nil)
	if !errors.Is(err, ErrOff) || ran {
		t.Errorf("a switched-off module's operation: %v, ran %v", err, ran)
	}
	if status, _ := Status(err); status != http.StatusServiceUnavailable {
		t.Errorf("status %d", status)
	}
	if _, err := gate(handler, "GetHealth")(t.Context(), nil, nil, nil); err != nil || !ran {
		t.Errorf("the core's operation: %v, ran %v", err, ran)
	}
	if _, err := Operations([]module.Built{{Name: "odd", API: &api.GifsPart{}}}); err == nil {
		t.Error("an API of another shape escapes its switch")
	}
}

// A stored row that is no switch now (an always-on module's, a renamed
// module's) switches nothing, and is said once.
func TestAStoredRowThatIsNoSwitchIsIgnored(t *testing.T) {
	var logged bytes.Buffer
	s, err := NewSet(nil, []module.Module{{Name: "gifs"}, {Name: "holds", AlwaysOn: true}}, nil, slog.New(slog.NewTextHandler(&logged, nil)))
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]row{"holds": {on: false}, "renamed": {on: false}, "gifs": {on: false}}
	s.apply(t.Context(), rows)
	s.apply(t.Context(), rows)
	if !s.On("holds") || !s.Stored("holds") || !s.On("renamed") || s.On("gifs") || s.Stored("gifs") {
		t.Errorf("holds %v/%v, renamed %v, gifs %v/%v", s.On("holds"), s.Stored("holds"), s.On("renamed"), s.On("gifs"), s.Stored("gifs"))
	}
	if n := strings.Count(logged.String(), "a stored switch is ignored"); n != 2 {
		t.Errorf("logged %d times:\n%s", n, logged.String())
	}
}
