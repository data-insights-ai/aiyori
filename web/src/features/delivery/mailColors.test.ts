// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The mails' colours (internal/modules/delivery/internal/letter/page.go)
// are the design system's: each line there names its token, whose value
// in the design system's stylesheet must be the colour it holds.
import { readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { resolve } from 'node:path';

const page = readFileSync(
  resolve(__dirname, '../../../../internal/modules/delivery/internal/letter/page.go'),
  'utf8',
);
const css = readFileSync(
  createRequire(import.meta.url).resolve('@data-insights-ai/ui/styles.css'),
  'utf8',
);

/** A token's hex value; var() references are followed. */
function token(name: string): string | undefined {
  const value = new RegExp(`--di-${name}:\\s*([^;]+);`).exec(css)?.[1]?.trim();
  const ref = value && /^var\(--di-([a-z0-9-]+)\)$/.exec(value)?.[1];
  return ref ? token(ref) : value?.toLowerCase();
}

// `Name: "#rrggbb", // --di-token` of the palette.
const lines = [...page.matchAll(/^\s*\w+:\s*"(#[0-9a-f]{6})",\s*\/\/ --di-([a-z0-9-]+)/gm)];

test('the palette names its colours', () => {
  expect(lines.length).toBeGreaterThanOrEqual(15);
});

test.each(lines.map((m) => [m[2] ?? '', m[1] ?? '']))('--di-%s is %s', (name, colour) => {
  expect(token(name)).toBe(colour);
});
