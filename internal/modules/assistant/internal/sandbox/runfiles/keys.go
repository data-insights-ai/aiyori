// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runfiles

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
)

// keyPath is the api's internal route that makes and deletes the key of a
// running script whose person agreed that it reads the run's channel (docs/explanation/agent-tools.md). Only the work role's certificate reaches it.
const keyPath = "/internal/sandbox-runs/{run}/key"

// issuedKey is the internal route's answer: the token, shown only here.
type issuedKey struct {
	Token string `json:"token"`
}

// issueKey makes the run's key; any run that may not have one is 404,
// without saying why. The token is never logged or cached.
func issueKey(keys *sandbox.ScriptKeys) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		run, err := uuid.Parse(r.PathValue("run"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		token, err := keys.Issue(r.Context(), run)
		switch {
		case errors.Is(err, assistant.ErrNotFound):
			http.NotFound(w, r)
			return
		case err != nil:
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.MarshalWrite(w, issuedKey{Token: token})
	})
}

// deleteKey deletes the run's key, if it has one.
func deleteKey(keys *sandbox.ScriptKeys) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		run, err := uuid.Parse(r.PathValue("run"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if err := keys.Delete(r.Context(), run); err != nil {
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// Issue gets the key of a running run from the api (assistant.RunKeys).
func (c *Client) Issue(ctx context.Context, runID uuid.UUID) (string, error) {
	resp, err := c.key(ctx, http.MethodPost, runID)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("run key: status %d", resp.StatusCode)
	}
	var out issuedKey
	if err := json.UnmarshalRead(io.LimitReader(resp.Body, 4096), &out); err != nil || out.Token == "" {
		return "", errors.New("run key: unreadable answer")
	}
	return out.Token, nil
}

// Delete deletes the key of a run that ended (assistant.RunKeys).
func (c *Client) Delete(ctx context.Context, runID uuid.UUID) error {
	resp, err := c.key(ctx, http.MethodDelete, runID)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("run key: status %d", resp.StatusCode)
	}
	return nil
}

func (c *Client) key(ctx context.Context, method string, runID uuid.UUID) (*http.Response, error) {
	u := c.base.JoinPath("internal", "sandbox-runs", url.PathEscape(runID.String()), "key")
	req, err := http.NewRequestWithContext(ctx, method, u.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("run key: %w", err)
	}
	return resp, nil
}

// Keys is c as the runner's port; none without an api to ask.
func Keys(c *Client) sandbox.RunKeys {
	if c == nil {
		return nil
	}
	return c
}
