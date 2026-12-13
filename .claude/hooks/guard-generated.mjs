#!/usr/bin/env node
// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// PreToolUse hook: refuses an edit of a generated file and names the
// source to change instead (AGENTS.md, Boundaries). Same list as the
// Makefile's GENERATED, except the Caddyfile and rules.yml, whose
// hand-written parts may be edited.
import { readFileSync } from 'node:fs';
import { locate } from './repo.mjs';

const generated = [
  [/\.gen\.(go|ts)$/, 'api/core.yaml or api/modules/*.yaml'],
  [/(^|\/)postgres\/gen\//, "the package's postgres/queries/ or migrations"],
  [/^api\/openapi\.yaml$/, 'api/core.yaml or api/modules/*.yaml'],
  [/^sqlc\.yaml$/, 'the postgres/queries/ directories'],
  [/^web\/public\/llms\.txt$/, 'the MCP tools in internal/modules/mcp'],
];

const input = JSON.parse(readFileSync(0, 'utf8'));
const file = input.tool_input?.file_path ?? input.tool_input?.notebook_path;
if (!file) process.exit(0);
const where = locate(file, input.cwd ?? process.cwd());
if (!where) process.exit(0);
const { path } = where;
for (const [pattern, source] of generated) {
  if (pattern.test(path)) {
    process.stderr.write(`${path} is generated: change ${source}, then run make generate.\n`);
    process.exit(2);
  }
}
