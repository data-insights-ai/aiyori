// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// What carries a message's text to post later has the body a post has
// (256 KiB: 40000 characters, up to 4 bytes each, and JSON's escapes);
// the rest keeps the api's default.
func TestADraftAndAScheduledMessageGetAPostsBody(t *testing.T) {
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	for path, methods := range map[string]map[string]float64{
		"/drafts":             {"PUT": 256 << 10, "GET": 0},
		"/scheduled-messages": {"POST": 256 << 10, "GET": 0},
		"/scheduled-messages/{scheduledMessageId}": {"PATCH": 256 << 10, "GET": 0, "DELETE": 0},
		"/reminders": {"POST": 0, "GET": 0},
	} {
		item := spec.Paths.Find(path)
		if item == nil {
			t.Fatalf("the contract has no %s", path)
		}
		for method, want := range methods {
			if got, _ := item.GetOperation(method).Extensions["x-body-limit"].(float64); got != want {
				t.Errorf("%s %s: x-body-limit %v, want %v", method, path, got, want)
			}
		}
	}
}
