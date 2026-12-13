// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package api holds the server interface and types generated from
// api/openapi.yaml, which modgen bundles from api/core.yaml and the
// modules' fragments, and the part each fragment's handlers fill
// (parts.gen.go). Modules implement their operations in their httpapi
// packages; internal/app assembles the parts into one server.
package api

//go:generate go run ../module/cmd/modgen -root ../..
//go:generate go tool oapi-codegen -config oapi-codegen.yaml ../../api/openapi.yaml
