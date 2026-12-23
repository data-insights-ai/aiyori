// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"context"
	"uuid"
)

// Cause is the workflow run a commit came from: its own step, or an
// assistant answering for it. The zero Cause is a person, or an assistant
// no workflow asked.
type Cause struct {
	WorkflowID uuid.UUID
	RunDepth   int
}

// Causes is where a kept version came from, for the workflows that hear
// of it (docs/explanation/workflows.md, "Loops").
type Causes struct {
	// RunDepth is the highest depth of the runs with a commit in it; nil
	// when no run has one.
	RunDepth *int
	// WorkflowID is the workflow every commit came from; zero when people
	// or several workflows wrote.
	WorkflowID uuid.UUID
}

// causesOf sums up the distinct causes of a version's commits.
func causesOf(all []Cause) Causes {
	var out Causes
	for i, c := range all {
		if c.WorkflowID != (uuid.UUID{}) && (out.RunDepth == nil || c.RunDepth > *out.RunDepth) {
			out.RunDepth = new(c.RunDepth)
		}
		switch {
		case i == 0:
			out.WorkflowID = c.WorkflowID
		case c.WorkflowID != out.WorkflowID:
			out.WorkflowID = uuid.UUID{}
		}
	}
	return out
}

// tellSaved tells screens and modules of d's version just kept, the one
// before it being after.
func tellSaved(ctx context.Context, tx Store, d Document, after int) error {
	causes, err := tx.Causes(ctx, d.ID, after, d.Version)
	if err != nil {
		return err
	}
	if err := tx.Emit(ctx, d.event(Saved)); err != nil {
		return err
	}
	e := d.event(Saved)
	e.Causes = new(causesOf(causes))
	return tx.Emit(ctx, e)
}
