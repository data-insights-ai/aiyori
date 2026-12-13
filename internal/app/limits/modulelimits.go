// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package limits

import (
	kitratelimit "github.com/bds421/rho-kit/app/ratelimit/v2"
	kitapp "github.com/bds421/rho-kit/app/v2"

	"github.com/data-insights-ai/aiyori/internal/module"
)

// ModuleLimiters are the keyed limiters the modules declare
// (module.Module.Limits), registered with the others in serve and handed
// out by name (module.Core.Limiter), so every limit lives in the one
// rho-kit registry. serve gives them kitratelimit.WithRedis, so each limit
// holds for all replicas.
func ModuleLimiters(modules []module.Module, opts ...kitratelimit.Option) []kitapp.Module {
	var limiters []kitapp.Module
	for _, m := range modules {
		for _, l := range m.Limits {
			limiters = append(limiters, kitratelimit.Keyed(l.Name, l.Count, l.Window, opts...))
		}
	}
	return limiters
}

// WithModuleLimiters registers the modules' limiters with b.
func WithModuleLimiters(b *kitapp.Builder, modules []module.Module, opts ...kitratelimit.Option) *kitapp.Builder {
	for _, l := range ModuleLimiters(modules, opts...) {
		b = b.With(l)
	}
	return b
}

// Keyed is module.Core.Limiter: the registered keyed limiter of
// that name, nil for one serve has not registered.
func Keyed(infra kitapp.Infrastructure) func(string) module.Limiter {
	return func(name string) module.Limiter {
		if l := kitratelimit.KeyedLimiter(infra, name); l != nil {
			return l
		}
		return nil
	}
}
