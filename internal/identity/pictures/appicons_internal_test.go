// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package pictures

import "testing"

func TestAHomeScreenNameIsCutAtAWord(t *testing.T) {
	for name, want := range map[string]string{
		"Acme":                        "Acme",
		"Twelve chars":                "Twelve chars",
		"Data Insights GmbH":          "Data",
		"Acme Corp, Vienna":           "Acme Corp",
		"Forschungsgemeinschaft Wien": "Forschungsg…",
		"Ünïcödé Wörkspäcé für alle":  "Ünïcödé",
		"Österreichischebundesbahnen": "Österreichi…",
		"😀😀😀😀😀😀😀😀😀😀😀😀😀": "😀😀😀😀😀😀😀😀😀😀😀…",
	} {
		got := shortName(name)
		if got != want {
			t.Errorf("shortName(%q) = %q, want %q", name, got, want)
		}
	}
}
