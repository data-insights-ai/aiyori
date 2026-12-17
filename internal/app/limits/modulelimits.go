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

// WorkLimiters are the modules' keyed limiters the work role counts too
// (module.Limit.Work), registered in its own builder on the same Redis:
// only these, as the work login's ACL grants exactly their keys
// (WorkKeys).
func WorkLimiters(modules []module.Module, opts ...kitratelimit.Option) []kitapp.Module {
	var limiters []kitapp.Module
	for _, l := range workLimits(modules) {
		limiters = append(limiters, kitratelimit.Keyed(l.Name, l.Count, l.Window, opts...))
	}
	return limiters
}

// WorkKeys are the Redis key patterns of the work role's limiters, as
// rho-kit's WithRedis names a keyed limiter's keys
// (ratelimit:keyed:<name>:<key>): what the work login's ACL grants it of
// the limiters' keys, and no other.
func WorkKeys(modules []module.Module) []string {
	var keys []string
	for _, l := range workLimits(modules) {
		keys = append(keys, "ratelimit:keyed:"+l.Name+":*")
	}
	return keys
}

func workLimits(modules []module.Module) []module.Limit {
	var out []module.Limit
	for _, m := range modules {
		for _, l := range m.Limits {
			if l.Work {
				out = append(out, l)
			}
		}
	}
	return out
}
