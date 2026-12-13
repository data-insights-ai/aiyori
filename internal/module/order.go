// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module

import "fmt"

// inOrder builds the modules, each after the modules it needs, with
// their offers in Core.Needed: build returns what module i built and its
// offer, skip leaves a module out (its offer stays nil for those that
// need it). The result keeps the list's order; a build that fails is left
// out and reported with every other error.
func inOrder[T any](modules []Module, core Core, skip func(i int) bool, build func(i int, core Core) (T, any, error)) ([]T, []error) {
	order, errs := buildOrder(modules)
	if order == nil {
		return nil, errs
	}
	built := make([]*T, len(modules))
	offers := map[string]any{}
	for _, i := range order {
		if skip(i) {
			continue
		}
		m := modules[i]
		out, offer, err := build(i, core.needing(m.Needs, offers).switched(m))
		if err != nil {
			errs = append(errs, fmt.Errorf("module %s: %w", m.Name, err))
			continue
		}
		offers[m.Name] = offer
		built[i] = &out
	}
	out := make([]T, 0, len(modules))
	for _, b := range built {
		if b != nil {
			out = append(out, *b)
		}
	}
	return out, errs
}

// needing is the core with the offers of the modules named by needs.
func (c Core) needing(needs []string, offers map[string]any) Core {
	c.Needed = make(map[string]any, len(needs))
	for _, name := range needs {
		c.Needed[name] = offers[name]
	}
	return c
}

// WithNeeds is the module of list named name with the modules it needs,
// through their needs too, in the list's order: what a test builds to
// run one module on the modules it calls.
func WithNeeds(list []Module, name string) []Module {
	index := map[string]int{}
	for i, m := range list {
		index[m.Name] = i
	}
	keep := map[string]bool{}
	var add func(name string)
	add = func(name string) {
		i, ok := index[name]
		if !ok || keep[name] {
			return
		}
		keep[name] = true
		for _, need := range list[i].Needs {
			add(need)
		}
	}
	add(name)
	var out []Module
	for _, m := range list {
		if keep[m.Name] {
			out = append(out, m)
		}
	}
	return out
}
