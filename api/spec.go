// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package apispec embeds the API contract, so the server reads the same
// file the generated code comes from (the scopes of API keys are derived
// from it). It replaces oapi-codegen's embedded copy, a gzipped base64
// blob that secret scanners mistook for keys.
package apispec

import _ "embed"

// YAML is api/openapi.yaml as committed.
//
//go:embed openapi.yaml
var YAML []byte
