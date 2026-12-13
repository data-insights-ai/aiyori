// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mcp

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// skillsListParams is skills/list's request (SEP-2640): a page's cursor.
type skillsListParams struct {
	mcp.ParamsBase
	Cursor string `json:"cursor,omitempty"`
}

// skillsListResult is a page of skills/list.
type skillsListResult struct {
	mcp.ResultBase
	Skills     []skillEntry `json:"skills"`
	NextCursor string       `json:"nextCursor,omitempty"`
}

// skillEntry is a skill as the server lists it; resources is an array of
// files, or "dynamic".
type skillEntry struct {
	URI         string         `json:"uri"`
	Frontmatter map[string]any `json:"frontmatter"`
	Resources   any            `json:"resources"`
}

// errEntry is an entry the extension calls invalid: no resources, or
// neither an array nor "dynamic". The host must not load it.
var errEntry = errors.New("mcp: an invalid skill entry")

// Skills implements connectors.Remote: every page of skills/list, if the
// server declares the extension. An entry that is not valid is left out.
func (c *Client) Skills(ctx context.Context, e connectors.Endpoint) ([]connectors.RemoteSkill, error) {
	s, err := c.session(ctx, e)
	if err != nil {
		return nil, err
	}
	defer func() { _ = s.Close() }() // a stateless session holds nothing
	if init := s.InitializeResult(); init == nil || init.Capabilities == nil || init.Capabilities.Extensions[skillsExtension] == nil {
		return nil, connectors.ErrNoSkills
	}
	var out []connectors.RemoteSkill
	params := &skillsListParams{}
	for range maxPages {
		page, err := mcp.CallCustomMethod[*skillsListParams, *skillsListResult](ctx, s, "skills/list", params)
		if err != nil {
			return nil, err
		}
		for _, entry := range page.Skills {
			if rs, err := remoteSkill(entry); err == nil && len(out) < maxSkills {
				out = append(out, rs)
			}
		}
		if page.NextCursor == "" {
			break
		}
		params = &skillsListParams{Cursor: page.NextCursor}
	}
	return out, nil
}

func remoteSkill(e skillEntry) (connectors.RemoteSkill, error) {
	rs := connectors.RemoteSkill{URI: e.URI, Frontmatter: e.Frontmatter}
	switch v := e.Resources.(type) {
	case string:
		if v != "dynamic" {
			return rs, errEntry
		}
		rs.Dynamic = true
		return rs, nil
	case []any:
		for _, item := range v {
			f, ok := remoteFile(item)
			if !ok {
				return rs, errEntry
			}
			rs.Files = append(rs.Files, f)
		}
		return rs, nil
	default:
		return rs, errEntry
	}
}

func remoteFile(item any) (connectors.RemoteFile, bool) {
	m, ok := item.(map[string]any)
	if !ok {
		return connectors.RemoteFile{}, false
	}
	uri, okURI := m["uri"].(string)
	digest, okDigest := m["digest"].(string)
	size, okSize := m["size"].(float64)
	if !okURI || !okDigest || !okSize || size < 0 || size != float64(int64(size)) {
		return connectors.RemoteFile{}, false
	}
	return connectors.RemoteFile{URI: uri, Digest: digest, Size: int64(size)}, true
}
