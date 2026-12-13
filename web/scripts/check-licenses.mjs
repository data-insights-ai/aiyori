// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Fails when a dependency of the web app has a license we may not use.
// Reads the output of `pnpm licenses list --json` from stdin: with --prod
// the production dependencies, which ship in the built app and must have a
// license that lets them ship within Aiyori under its own; with --dev the
// development tools, which run only on a developer's machine or in CI and
// never reach a built artifact (deploy/web/Dockerfile copies only the
// builds, web/dist and docs/.vitepress/dist; deploy/compose/hardening_test.go
// checks it).
import { readFileSync } from 'node:fs';

const shipping = [
  'Apache-2.0',
  'MIT',
  'BSD-2-Clause',
  'BSD-3-Clause',
  'ISC',
  'MPL-2.0',
  'Unlicense',
  'Zlib',
  '0BSD',
];

// Permissive or data licenses that only development tools use.
const toolsOnly = ['BlueOak-1.0.0', 'Python-2.0', 'CC-BY-4.0', 'CC0-1.0'];

const dev = process.argv.includes('--dev');
const allowed = new Set(dev ? [...shipping, ...toolsOnly] : shipping);

const exempt = new Set([
  // The design system is under its own license (© datAInsights GmbH): it
  // may be used to build, run and distribute datAInsights products and
  // changed versions of them, which Aiyori is (ADR 0025).
  '@data-insights-ai/ui',
  // LGPL-3.0 lint tools, allowed as development tools only: they read
  // our code and are never linked into or shipped with it.
  ...(dev ? ['eslint-plugin-sonarjs', '@sonarsource/analyzer-commons-configurations'] : []),
]);

// "MIT AND ISC" needs every part allowed, "MIT OR CC0-1.0" one of them.
const bare = (part) => part.replace(/^\(|\)$/g, '');
const isAllowed = (license) =>
  bare(license)
    .split(' AND ')
    .every((term) =>
      bare(term)
        .split(' OR ')
        .some((part) => allowed.has(bare(part))),
    );

const byLicense = JSON.parse(readFileSync(0, 'utf8'));
const refused = Object.entries(byLicense)
  .filter(([license]) => !isAllowed(license))
  .flatMap(([license, packages]) =>
    packages
      .filter((p) => !exempt.has(p.name))
      .map((p) => `${p.name}@${p.versions.join(',')}: ${license}`),
  );

if (refused.length > 0) {
  const kind = dev ? 'development' : 'production';
  console.error(`Licenses not allowed for ${kind} dependencies:\n${refused.join('\n')}`);
  process.exit(1);
}
