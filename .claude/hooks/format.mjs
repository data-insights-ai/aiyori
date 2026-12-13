#!/usr/bin/env node
// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// PostToolUse hook: formats the file an agent just wrote, so `make lint`
// never fails on formatting. Go through golangci-lint fmt (gofmt and
// goimports as .golangci.yml sets them), the web app through its
// Prettier. About a second per file; a formatter's failure is reported,
// never blocks.
import { execFileSync } from 'node:child_process';
import { readFileSync, existsSync } from 'node:fs';
import { join } from 'node:path';
import { locate } from './repo.mjs';

const input = JSON.parse(readFileSync(0, 'utf8'));
const file = input.tool_input?.file_path;
const where = file ? locate(file, input.cwd ?? process.cwd()) : undefined;
if (!where) process.exit(0);
const { root, path } = where;
if (!existsSync(join(root, path))) process.exit(0);
if (/\.gen\.|(^|\/)gen\//.test(path)) process.exit(0);

function run(cmd, args, cwd) {
  try {
    execFileSync(cmd, args, { cwd, stdio: ['ignore', 'ignore', 'pipe'], timeout: 30_000 });
  } catch (err) {
    process.stderr.write(`format: ${cmd} ${args.join(' ')}: ${err.stderr ?? err.message}\n`);
  }
}

if (path.endsWith('.go')) {
  run('go', ['tool', '-modfile=tools/lint/go.mod', 'golangci-lint', 'fmt', path], root);
} else if (path.startsWith('web/') && /\.(tsx?|jsx?|mjs|css|json|md|ya?ml|html)$/.test(path)) {
  const prettier = join(root, 'web/node_modules/.bin/prettier');
  if (existsSync(prettier)) run(prettier, ['--write', '--ignore-unknown', path.slice(4)], join(root, 'web'));
}
