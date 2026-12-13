// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package steps

import (
	"context"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/imports"
)

// isOwnable reports whether a person's settings may come to account id:
// only to one an import made for that username (its id is the one the
// run that recorded it derives) whose person never had a way in. An
// archive is the uploading admin's input; an account matched or mapped to
// it, or one its person claimed, has settings that are the person's
// alone, which no admin sets.
func (w *worker) isOwnable(ctx context.Context, id uuid.UUID, username string) (bool, error) {
	if ok, known := w.ownable[id]; known {
		return ok, nil
	}
	objects, err := w.s.p.Store.ObjectsOf(ctx, id)
	if err != nil {
		return false, err
	}
	ns := w.r.Namespace()
	made := slices.ContainsFunc(objects, func(o imports.Object) bool {
		return o.Namespace == ns && o.Kind == imports.KindPerson && o.Key == username && objectID(ns, imports.KindPerson, username, o.RunID.String()) == id
	})
	ok := false
	if made {
		if ok, err = w.s.p.People.ImportUnclaimed(ctx, id); err != nil {
			return false, err
		}
	}
	w.ownable[id] = ok
	return ok, nil
}

// ownableOnly are the overrides of list whose accounts are ownable.
func (w *worker) ownableOnly(ctx context.Context, list []override) ([]override, error) {
	out := list[:0:0]
	for _, o := range list {
		ok, err := w.isOwnable(ctx, o.userID, o.username)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, o)
		}
	}
	return out, nil
}
