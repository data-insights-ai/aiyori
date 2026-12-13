// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answering

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// An answer names every file its turns read, those of the turns before a
// confirmation too, each once; one the model linked is not added again.
func TestAnAnswerNamesWhatItsTurnsRead(t *testing.T) {
	t.Parallel()
	offer := module.ToolSource{Name: "Offer", Link: "https://docs.google.com/document/d/o/edit"}
	contract := module.ToolSource{Name: "Contract", Link: "https://drive.google.com/file/d/c/view"}
	turns := []runs.Turn{
		{Results: []runs.ToolResult{{Read: []module.ToolSource{offer}}}}, // before the confirmation
		{Results: []runs.ToolResult{{Read: []module.ToolSource{contract, offer}}}},
	}
	got := withSources("See [the offer]("+offer.Link+").\n", readIn(turns))
	if want := "See [the offer](" + offer.Link + ").\n\n[Contract](" + contract.Link + ")"; got != want {
		t.Errorf("%q", got)
	}
	if got := withSources("", readIn(turns)); got != "" {
		t.Errorf("an empty answer gained %q", got)
	}
}

// A source without a link (the calendar) is named unless the text names it.
func TestAnAnswerNamesTheCalendarItRead(t *testing.T) {
	t.Parallel()
	calendar := module.ToolSource{Name: "calendar 2026-12-01 – 2026-12-08"}
	turns := []runs.Turn{{Results: []runs.ToolResult{{Read: []module.ToolSource{calendar, calendar}}}}}
	if got, want := withSources("Tuesday is free.", readIn(turns)), "Tuesday is free.\n\n"+calendar.Name; got != want {
		t.Errorf("%q", got)
	}
	if got := withSources("From your "+calendar.Name+": Tuesday is free.", readIn(turns)); got != "From your "+calendar.Name+": Tuesday is free." {
		t.Errorf("a named source was added again: %q", got)
	}
}
