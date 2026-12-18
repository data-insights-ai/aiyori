// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module

import "fmt"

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
