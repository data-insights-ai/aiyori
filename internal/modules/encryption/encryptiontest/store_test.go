// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package encryptiontest_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/encryption/encryptiontest"
)

func TestTheFakeHoldsTheStoreContract(t *testing.T) {
	encryptiontest.StoreContract(t, func(*testing.T) encryptiontest.Stores { return encryptiontest.NewStore() })
}
