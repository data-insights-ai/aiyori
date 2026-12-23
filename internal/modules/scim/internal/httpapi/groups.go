// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"net/http"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/groups"
	"github.com/data-insights-ai/aiyori/internal/modules/scim/internal/protocol"
)

func (e *Endpoint) groupResource(g groups.Group, members bool) map[string]any {
	res := protocol.Group{ID: g.ID, ExternalID: g.ExternalID, DisplayName: g.DisplayName, Members: g.Members}
	return protocol.GroupResource(res, protocol.Meta{Created: g.CreatedAt, Modified: g.UpdatedAt, Location: e.base + "/Groups/" + g.ID.String()},
		e.userLocation, members)
}

// withMembers reports whether the answer lists members: not when the
// request excludes them, as Entra asks of a group it only checks.
func withMembers(r *http.Request) bool {
	for a := range strings.SplitSeq(r.URL.Query().Get("excludedAttributes"), ",") {
		if strings.EqualFold(strings.TrimSpace(a), "members") {
			return false
		}
	}
	return true
}

func managedOf(g protocol.Group) groups.Managed {
	return groups.Managed{ExternalID: g.ExternalID, DisplayName: g.DisplayName, Members: g.Members}
}

// caller is the connection, which the groups module trusts the module to
// have checked.
func (e *Endpoint) caller(r *http.Request, write bool) (identity.ProvisioningAccount, error) {
	return e.provisioning.Caller(r.Context(), write)
}

func (e *Endpoint) listGroups(r *http.Request) (int, any, error) {
	by, err := e.caller(r, false)
	if err != nil {
		return 0, nil, err
	}
	f, err := filter(r, "displayName", "externalId")
	if err != nil {
		return 0, nil, err
	}
	start, count, err := page(r)
	if err != nil {
		return 0, nil, err
	}
	q := groups.ManagedQuery{Offset: start - 1, Limit: count}
	switch f.Attr {
	case "displayName":
		q.DisplayName = f.Value
	case "externalId":
		q.ExternalID = f.Value
	}
	found, total, err := e.groups.ManagedGroups(r.Context(), by, q)
	if err != nil {
		return 0, nil, err
	}
	out := make([]map[string]any, len(found))
	for i, g := range found {
		out[i] = e.groupResource(g, withMembers(r))
	}
	return http.StatusOK, protocol.List(total, start, out), nil
}

func (e *Endpoint) getGroup(r *http.Request) (int, any, error) {
	by, id, err := e.groupCall(r, false)
	if err != nil {
		return 0, nil, err
	}
	g, err := e.groups.ManagedGroup(r.Context(), by, id)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, e.groupResource(g, withMembers(r)), nil
}

func (e *Endpoint) groupCall(r *http.Request, write bool) (identity.ProvisioningAccount, uuid.UUID, error) {
	by, err := e.caller(r, write)
	if err != nil {
		return identity.ProvisioningAccount{}, uuid.UUID{}, err
	}
	id, err := pathID(r)
	return by, id, err
}

func readGroup(r *http.Request) (groups.Managed, error) {
	raw, err := body(r)
	if err != nil {
		return groups.Managed{}, err
	}
	res, err := protocol.Decode(raw)
	if err != nil {
		return groups.Managed{}, err
	}
	g, err := protocol.GroupOf(res)
	return managedOf(g), err
}

func (e *Endpoint) createGroup(r *http.Request) (int, any, error) {
	by, err := e.caller(r, true)
	if err != nil {
		return 0, nil, err
	}
	m, err := readGroup(r)
	if err != nil {
		return 0, nil, err
	}
	g, err := e.groups.CreateManaged(r.Context(), by, m)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusCreated, e.groupResource(g, true), nil
}

func (e *Endpoint) replaceGroup(r *http.Request) (int, any, error) {
	by, id, err := e.groupCall(r, true)
	if err != nil {
		return 0, nil, err
	}
	m, err := readGroup(r)
	if err != nil {
		return 0, nil, err
	}
	g, err := e.groups.ReplaceManaged(r.Context(), by, id, m)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, e.groupResource(g, true), nil
}

// patchGroup applies the operations to the Group as it is, locked, and
// sets the result. It answers 204, as Entra and Okta take for a group.
func (e *Endpoint) patchGroup(r *http.Request) (int, any, error) {
	by, id, err := e.groupCall(r, true)
	if err != nil {
		return 0, nil, err
	}
	raw, err := body(r)
	if err != nil {
		return 0, nil, err
	}
	ops, err := protocol.ParsePatch(raw)
	if err != nil {
		return 0, nil, err
	}
	_, err = e.groups.ChangeManaged(r.Context(), by, id, func(m groups.Managed) (groups.Managed, error) {
		res := e.groupResource(groups.Group{ID: id, ExternalID: m.ExternalID, DisplayName: m.DisplayName, Members: m.Members}, true)
		if err := protocol.Apply(res, ops); err != nil {
			return groups.Managed{}, err
		}
		changed, err := protocol.GroupOf(res)
		return managedOf(changed), err
	})
	if err != nil {
		return 0, nil, err
	}
	return http.StatusNoContent, nil, nil
}

func (e *Endpoint) deleteGroup(r *http.Request) (int, any, error) {
	by, id, err := e.groupCall(r, true)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusNoContent, nil, e.groups.DeleteManaged(r.Context(), by, id)
}
