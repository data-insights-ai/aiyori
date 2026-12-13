// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Command modgen writes what the modules' contract fragments and
// directories decide (docs/adr/0018-feature-modules.md): the published
// api/openapi.yaml bundled from api/core.yaml and api/modules/*.yaml, the
// operations per fragment in internal/api/parts.gen.go, sqlc.yaml for every
// postgres/queries directory, and the modules' body limits and streaming
// routes in the Caddyfile and the Prometheus rules. go generate in
// internal/api runs it, before oapi-codegen reads the bundle.
package main

import (
	"flag"
	"fmt"
	"os"
)

func main() {
	root := flag.String("root", ".", "the repository's root")
	flag.Parse()
	if err := run(*root); err != nil {
		fmt.Fprintln(os.Stderr, "modgen:", err)
		os.Exit(1)
	}
}

// run writes every output from the sources under root.
func run(root string) error {
	c, err := loadContract(root)
	if err != nil {
		return err
	}
	steps := []func() error{
		func() error { return c.write(root) },
		func() error { return writeParts(root, c) },
		func() error { return writeSQLC(root) },
		func() error { return writeDeploy(root, c) },
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}
