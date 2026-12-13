// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package googleapi

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"net/url"

	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// MailLabels implements google.Gmail: labels.list.
func (c *Client) MailLabels(ctx context.Context, access, user string) ([]google.MailLabel, error) {
	var a struct {
		Labels []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"labels"`
	}
	if err := c.get(ctx, access, c.user(user)+"/labels", &a); err != nil {
		return nil, err
	}
	out := make([]google.MailLabel, len(a.Labels))
	for i, l := range a.Labels {
		out[i] = google.MailLabel{ID: l.ID, Name: l.Name, Kind: l.Type}
	}
	return out, nil
}

// ModifyMail implements google.Gmail: messages.modify, or
// threads.modify for a whole thread.
func (c *Client) ModifyMail(ctx context.Context, access, user, id string, thread bool, add, remove []string) error {
	kind := "/messages/"
	if thread {
		kind = "/threads/"
	}
	body, err := json.Marshal(map[string]any{"addLabelIds": nonNil(add), "removeLabelIds": nonNil(remove)})
	if err != nil {
		return err
	}
	return c.change(ctx, http.MethodPost, access, c.user(user)+kind+url.PathEscape(id)+"/modify", body, nil)
}

// nonNil is list, an empty one for none: Google takes [] but not null.
func nonNil(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}
