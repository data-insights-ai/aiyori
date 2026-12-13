// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A folder is one domain a reader can hold in mind, named after it
// (docs/explanation/frontend.md, "Folders"). The limits make a folder
// split by domain before it grows into several; a mock server's seed
// data runs longer.
const maxFiles = 12;
const maxMockFiles = 25;
/** Names of a kind of code, not of a domain: they collect anything. */
const technical = new Set([
  'common',
  'components',
  'helpers',
  'hooks',
  'lib',
  'misc',
  'shared',
  'types',
  'utils',
]);

// Vite lists the files without loading them.
const sources = Object.keys(
  import.meta.glob(['../**/*.{ts,tsx}', '!../**/*.test.{ts,tsx}', '!../**/*.d.ts']),
);

const folderOf = (file: string) => file.slice(0, file.lastIndexOf('/'));

test('every folder of src holds at most 12 source files, a mocks folder 25', () => {
  const perFolder = new Map<string, number>();
  for (const file of sources) {
    const folder = folderOf(file);
    perFolder.set(folder, (perFolder.get(folder) ?? 0) + 1);
  }
  const over = [...perFolder]
    .filter(([f, n]) => n > (f.endsWith('/mocks') ? maxMockFiles : maxFiles))
    .map(([f, n]) => `${f}: ${String(n)}`);
  expect(sources.length).toBeGreaterThan(100);
  expect(over).toEqual([]);
});

test('no folder is named after a kind of code', () => {
  const named = new Set(
    sources.flatMap((file) =>
      folderOf(file)
        .split('/')
        .filter((part) => technical.has(part)),
    ),
  );
  expect([...named]).toEqual([]);
});
