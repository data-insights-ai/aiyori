// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package egress

import (
	"net/http"
	"time"
)

// Limits of a Client ID Metadata Document (docs/explanation/mcp-oauth.md): a client names its
// document by its URL, so anyone on the internet chooses what Aiyori
// fetches; it is small and on the client's own host.
const (
	documentTimeout = 5 * time.Second
	// MaxDocument bounds the document; the draft's clients stay far below.
	MaxDocument = 16 << 10
)

// ClientMetadata is the client that fetches OAuth clients' metadata
// documents (rho-kit's auth/oauth2/server reads them with it): public
// https only, never a listed host, no redirect (the URL is the client's
// identity, so another host must not answer for it), MaxDocument at most.
func (c *Client) ClientMetadata() *http.Client { return c.documents }
