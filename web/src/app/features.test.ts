// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from 'vitest';

import goList from '../../../internal/app/features/features.go?raw';
import webList from './features.ts?raw';
import boundaries from '../../.dependency-cruiser.json';
import { slot } from '../features/slots';
import './features';

// The web app's features mirror the server: each takes the name of a Go
// module (internal/app/features), of a core (internal/<core>, the folders
// with a README) or of a core's part (internal/<core>/<part>). These are
// the exceptions, each with its reason.

/** Web features the server has no package of that name for. */
const webOnly: Record<string, string> = {
  // identity's root reads the workspace (workspace.go), identity/settings
  // changes it and chat/statistics counts its activity: no one package.
  workspace: 'the workspace, its settings and statistics, shown together',
};

/** Go modules without a page, part or event in the web app. */
const serverOnly: Record<string, string> = {
  agents: 'the A2A and AG-UI endpoints for outside agents and apps',
  mcp: 'the MCP endpoint for agents',
  demo: 'the demo role that seeds a demo instance through the API',
  invocations: 'the invocation log, grants and consent, shown from step 2 of ADR 0040 on',
};

/** Cores the web app reaches below its features, not as one. */
const belowFeatures: Record<string, string> = {
  realtime: 'the one connection that carries the events of every feature: src/realtime/',
};

// Folders under a core that are its adapters or test helpers, not parts.
const notParts = /^(httpapi|postgres|redis|testdata|\w+test)$/;

const goModules = [...goList.matchAll(/^\t\t(\w+)\.Module\(\),$/gm)].map((m) => m[1] ?? '');
const webFeatures = [...webList.matchAll(/from '\.\.\/features\/(\w+)\/manifest'/g)].map(
  (m) => m[1] ?? '',
);
const cores = Object.keys(import.meta.glob('../../../internal/*/README.md')).map(
  (path) => path.split('/').at(-2) ?? '',
);
const coreParts = Object.keys(import.meta.glob('../../../internal/*/*/*.go'))
  .map((path) => path.split('/').slice(-3, -1))
  .filter(([core, part]) => cores.includes(core ?? '') && !notParts.test(part ?? ''))
  .map(([, part]) => part ?? '');

test('the lists are read', () => {
  expect(goModules.length).toBeGreaterThan(10);
  expect(webFeatures.length).toBeGreaterThan(10);
  expect(cores).toContain('chat');
  expect(coreParts).toContain('files');
});

test('each web feature is named as a Go module, a core or a core part', () => {
  const server = new Set([...goModules, ...cores, ...coreParts]);
  expect(webFeatures.filter((f) => !server.has(f) && !(f in webOnly))).toEqual([]);
  // An exception the server catches up with goes from the list.
  expect(Object.keys(webOnly).filter((f) => server.has(f) || !webFeatures.includes(f))).toEqual([]);
});

test('each Go module and core has its web feature', () => {
  const web = new Set(webFeatures);
  expect(
    [...goModules, ...cores].filter(
      (m) => !web.has(m) && !(m in serverOnly) && !(m in belowFeatures),
    ),
  ).toEqual([]);
  expect(Object.keys(belowFeatures).filter((c) => web.has(c) || !cores.includes(c))).toEqual([]);
  expect(Object.keys(serverOnly).filter((m) => web.has(m) || !goModules.includes(m))).toEqual([]);
});

/** The features a pattern of the boundary rule names, `^src/features/(a|b)/`. */
const namedBy = (pattern: string | undefined) =>
  /^\^src\/features\/\(([a-z|]+)\)\/$/
    .exec(pattern ?? '')?.[1]
    ?.split('|')
    .sort() ?? [];

test('the boundary of the cores names each feature folder once: a core or a module', () => {
  const rule = boundaries.forbidden.find((r) => r.name === 'core-names-no-module');
  const from = namedBy(rule?.from.path);
  const to = namedBy(rule?.to.pathNot?.[0]);
  const modules = new Set(goModules);
  // The cores the rule guards are the cores it lets them use.
  expect(from).toEqual(to);
  // Every feature folder is a core or a Go module's feature, never both.
  const folders = Object.keys(import.meta.glob('../features/*/manifest.ts'))
    .map((path) => path.split('/').at(-2) ?? '')
    .sort();
  expect(folders).toEqual([...webFeatures].sort());
  expect(folders.filter((f) => from.includes(f) === modules.has(f))).toEqual([]);
});

// A slot that serves one thing takes its first filler; a second one would
// be left out without a word. Each has at most one, a built-in connector
// at most one panel per name.
test('a slot with one owner has at most one filler', () => {
  for (const key of ['groups', 'customEmoji', 'pushReceivers', 'sealing'] as const)
    expect(slot(key).length, key).toBeLessThanOrEqual(1);
  const connectors = slot('builtinConnectors').map((p) => p.connector);
  expect(connectors.filter((c, i) => connectors.indexOf(c) !== i)).toEqual([]);
});
