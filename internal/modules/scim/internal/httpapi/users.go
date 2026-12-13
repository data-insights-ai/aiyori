// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"net/http"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity/provisioning"
	"github.com/data-insights-ai/aiyori/internal/modules/scim/internal/protocol"
)

func (e *Endpoint) userLocation(id uuid.UUID) string { return e.base + "/Users/" + id.String() }

func (e *Endpoint) userResource(p provisioning.Provisioned) map[string]any {
	u := protocol.User{ID: p.User.ID, ExternalID: p.Managed.ExternalID, UserName: p.User.Email, DisplayName: p.User.DisplayName, Active: p.Active()}
	if p.Managed.TitleManaged {
		u.Title = &p.Title
	}
	return protocol.UserResource(u, protocol.Meta{Created: p.User.CreatedAt, Modified: p.Managed.UpdatedAt, Location: e.userLocation(p.User.ID)})
}

func accountOf(u protocol.User) provisioning.Account {
	return provisioning.Account{ExternalID: u.ExternalID, Email: u.UserName, DisplayName: u.DisplayName, Title: u.Title, Active: u.Active}
}

func (e *Endpoint) listUsers(r *http.Request) (int, any, error) {
	f, err := filter(r, "userName", "externalId")
	if err != nil {
		return 0, nil, err
	}
	start, count, err := page(r)
	if err != nil {
		return 0, nil, err
	}
	q := provisioning.UserQuery{Offset: start - 1, Limit: count}
	switch f.Attr {
	case "userName":
		q.Email = f.Value
	case "externalId":
		q.ExternalID = f.Value
	}
	found, total, err := e.provisioning.Users(r.Context(), q)
	if err != nil {
		return 0, nil, err
	}
	out := make([]map[string]any, len(found))
	for i, p := range found {
		out[i] = e.userResource(p)
	}
	return http.StatusOK, protocol.List(total, start, out), nil
}

func (e *Endpoint) getUser(r *http.Request) (int, any, error) {
	id, err := pathID(r)
	if err != nil {
		return 0, nil, err
	}
	p, err := e.provisioning.User(r.Context(), id)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, e.userResource(p), nil
}

// readUser reads a User resource of the request.
func readUser(r *http.Request) (provisioning.Account, error) {
	raw, err := body(r)
	if err != nil {
		return provisioning.Account{}, err
	}
	res, err := protocol.Decode(raw)
	if err != nil {
		return provisioning.Account{}, err
	}
	u, err := protocol.UserOf(res)
	return accountOf(u), err
}

func (e *Endpoint) createUser(r *http.Request) (int, any, error) {
	a, err := readUser(r)
	if err != nil {
		return 0, nil, err
	}
	p, err := e.provisioning.CreateUser(r.Context(), a)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusCreated, e.userResource(p), nil
}

func (e *Endpoint) replaceUser(r *http.Request) (int, any, error) {
	id, err := pathID(r)
	if err != nil {
		return 0, nil, err
	}
	a, err := readUser(r)
	if err != nil {
		return 0, nil, err
	}
	p, err := e.provisioning.UpdateUser(r.Context(), id, a)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, e.userResource(p), nil
}

// patchUser applies the operations to the User as it is and sets the
// result, so an operation on what the service keeps none of (Entra's
// enterprise attributes) changes nothing.
func (e *Endpoint) patchUser(r *http.Request) (int, any, error) {
	id, err := pathID(r)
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
	p, err := e.provisioning.User(r.Context(), id)
	if err != nil {
		return 0, nil, err
	}
	res := e.userResource(p)
	if err := protocol.Apply(res, ops); err != nil {
		return 0, nil, err
	}
	u, err := protocol.UserOf(res)
	if err != nil {
		return 0, nil, err
	}
	if p, err = e.provisioning.UpdateUser(r.Context(), id, accountOf(u)); err != nil {
		return 0, nil, err
	}
	return http.StatusOK, e.userResource(p), nil
}

func (e *Endpoint) deleteUser(r *http.Request) (int, any, error) {
	id, err := pathID(r)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusNoContent, nil, e.provisioning.RemoveUser(r.Context(), id)
}
