// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Command apidocs writes the documentation site's API reference from the
// contract into a docs directory (make docs-check); the mcp module's
// mcpdocs writes the MCP tools' pages beside it.
package main

import (
	"fmt"
	"os"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/apidocs"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: apidocs <docs directory>")
		os.Exit(2)
	}
	if err := run(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(docs string) error {
	spec, err := api.ReferenceSpec()
	if err != nil {
		return err
	}
	site, err := apidocs.Build(spec)
	if err != nil {
		return err
	}
	return apidocs.Write(docs, site)
}
