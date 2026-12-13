// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wiretest builds the encryption module on its in-memory stores,
// for the module list of the app's tests
// (internal/app/features/featurestest).
package wiretest

import (
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/encryptiontest"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/wire"
)

// Module is the encryption module in memory.
func Module() module.Module {
	return wire.On(func(module.Core) wire.Stores {
		s := encryptiontest.NewStore()
		return wire.Stores{Account: s.Account(), Devices: s.Devices(), Groups: s.Groups()}
	})
}
