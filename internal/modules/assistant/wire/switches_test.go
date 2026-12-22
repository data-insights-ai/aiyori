// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"errors"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/admission"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// offSwitches are the switches named off; a part is off with its module,
// as the api's and work's switches have it.
type offSwitches map[string]bool

func (s offSwitches) On(name string) bool {
	owner, _, _ := strings.Cut(name, ".")
	return !s[name] && !s[owner]
}
func (s offSwitches) Changed() <-chan struct{} { return nil }
func (s offSwitches) core() module.Core        { return module.Core{Switches: s} }

// runtime is a connectors runtime that offers one tool and answers.
type runtime struct{ runs.ConnectorRuntime }

func (runtime) Tools(context.Context, connectors.Run) (connectors.Offer, error) {
	return connectors.Offer{Tools: []connectors.Tool{{Name: "lookup"}}}, nil
}

func (runtime) Call(context.Context, connectors.Run, connectors.Tool, map[string]any, bool) (connectors.Result, error) {
	return connectors.Result{}, nil
}

// The assistants' runs wait while their part is off, and the remote
// connectors offer nothing and refuse calls while their part or the
// connectors module is off.
func TestTheAssistantsPartsFollowTheirSwitches(t *testing.T) {
	for _, off := range []offSwitches{{}, {"assistant.runs": true}, {"assistant": true}} {
		slots := admission.NewSlots(1, 1, nil)
		slots.HoldWhile(runsHeld(off.core()))
		release, ok, err := slots.TryAcquire(t.Context(), uuid.NewV7())
		if want := len(off) == 0; ok != want || err != nil {
			t.Errorf("runs with %v off: took a slot %v, %v", off, ok, err)
		}
		if ok {
			release()
		}
	}
	for _, off := range []offSwitches{{}, {"assistant.connectors": true}, {connectors.ModuleName: true}} {
		c := switchedConnectors{ConnectorRuntime: runtime{}, on: connectorsOn(off.core())}
		offer, err := c.Tools(t.Context(), connectors.Run{})
		_, called := c.Call(t.Context(), connectors.Run{}, connectors.Tool{}, nil, false)
		if on := len(off) == 0; err != nil || (len(offer.Tools) > 0) != on || errors.Is(called, errConnectorsOff) == on {
			t.Errorf("connectors with %v off: offer %v, %v; call %v", off, offer, err, called)
		}
	}
}
