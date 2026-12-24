// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module

import (
	"errors"
	"fmt"
)

// BuildAll configures and builds the modules in their order; a setting,
// a build or a check that fails fails the whole, with every error.
func BuildAll(modules []Module, env *Env, core Core) ([]Built, error) {
	builds := make([]Build, len(modules))
	for i, m := range modules {
		builds[i] = m.Configure(env)
	}
	if err := env.Err(); err != nil {
		return nil, err
	}
	out, errs := inOrder(modules, core, func(int) bool { return false }, func(i int, c Core) (Built, any, error) {
		p, err := builds[i](c)
		return Built{Module: modules[i], Provides: p}, p.Offers, err
	})
	known := Heard(out)
	for _, b := range out {
		errs = append(errs, b.check(known))
	}
	errs = append(errs, checkLiveBlocks(out))
	return out, errors.Join(errs...)
}

// buildOrder is the list's order with every module after the ones it
// needs, and a module listed twice as an error; a need not listed or a
// cycle leaves no order.
func buildOrder(modules []Module) ([]int, []error) {
	index := map[string]int{}
	var errs []error
	for i, m := range modules {
		if _, twice := index[m.Name]; twice {
			errs = append(errs, fmt.Errorf("module %s is listed twice", m.Name))
		}
		index[m.Name] = i
	}
	twice := len(errs)
	for _, m := range modules {
		for _, name := range m.Needs {
			if _, ok := index[name]; !ok {
				errs = append(errs, fmt.Errorf("module %s needs module %s, which is not listed", m.Name, name))
			}
		}
	}
	if len(errs) > twice {
		return nil, errs
	}
	var order []int
	state := make([]int, len(modules)) // 0 not visited, 1 visiting, 2 done
	var visit func(i int) error
	visit = func(i int) error {
		switch state[i] {
		case 1:
			return fmt.Errorf("module %s needs itself through its needs", modules[i].Name)
		case 2:
			return nil
		}
		state[i] = 1
		for _, name := range modules[i].Needs {
			if err := visit(index[name]); err != nil {
				return err
			}
		}
		state[i] = 2
		order = append(order, i)
		return nil
	}
	for i := range modules {
		if err := visit(i); err != nil {
			return nil, append(errs, err)
		}
	}
	return order, errs
}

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

// Need is the offer of the module name that the building module needs
// (Module.Needs, Core.Needed), as the type its root package offers. A
// module that is not built, offers nothing or offers another type fails
// the build with the same error everywhere, so no module runs quietly
// without what it needs. T is a pointer to the offered service, so a nil
// one counts as none.
func Need[T comparable](core Core, name string) (T, error) {
	var none T
	offer, ok := core.Needed[name].(T)
	if !ok || offer == none {
		return none, fmt.Errorf("the %s module offers no %T (Module.Needs)", name, none)
	}
	return offer, nil
}
