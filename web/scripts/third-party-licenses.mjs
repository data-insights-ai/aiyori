// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Writes the part of THIRD_PARTY_LICENSES (make third-party-licenses) for
// the npm packages that ship in a build: each package with its versions,
// its license and the license and notice files it carries. Reads the
// output of `pnpm licenses list --json` from stdin, the packages
// check-licenses.mjs allowed; the title of the part is the argument.
// datAInsights' own packages are in it too: the design system's license
// asks that every copy of it carries its text.
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';

const title = process.argv[2] ?? 'npm packages';
const notice = /^(licen[cs]e|copying|notice)(\.(md|txt|markdown))?$/i;

/** The license and notice files of a package's folder, each text once. */
function texts(paths) {
  const seen = new Set();
  for (const dir of paths) {
    for (const file of readdirSync(dir)
      .filter((f) => notice.test(f))
      .sort()) {
      seen.add(readFileSync(join(dir, file), 'utf8').trim());
    }
  }
  return [...seen];
}

const byLicense = JSON.parse(readFileSync(0, 'utf8'));
const packages = Object.values(byLicense)
  .flat()
  .sort((a, b) => a.name.localeCompare(b.name));

const rule = '-'.repeat(80);
let out = `${'='.repeat(80)}\n${title}\n${'='.repeat(80)}\n`;
for (const p of packages) {
  out += `\n${rule}\n${p.name} ${p.versions.join(', ')}\nLicense: ${p.license}${p.homepage ? `\nHomepage: ${p.homepage}` : ''}\n\n`;
  const found = texts(p.paths ?? []);
  out +=
    found.length > 0
      ? `${found.join('\n\n')}\n`
      : `The package carries no license file; its license is ${p.license}.\n`;
}
process.stdout.write(out);
