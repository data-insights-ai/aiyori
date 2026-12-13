// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package docs holds the handbook's pages in the binary, so the
// assistants answer from the handbook of the version they run, the one the
// web image serves at /docs/ (AI-16). Only the Markdown of the handbook is
// embedded; the website is built from the same files.
package docs

import "embed"

// Handbook is the handbook, in English: how-to/use and how-to/administer.
//
//go:embed how-to/use/*.md how-to/administer/*.md
var Handbook embed.FS
