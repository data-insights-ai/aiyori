// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { defineConfig } from 'eslint/config';
import reactHooks from 'eslint-plugin-react-hooks';
import sonarjs from 'eslint-plugin-sonarjs';
import tseslint from 'typescript-eslint';

// AGENTS.md: the browser never polls; a realtime event names what changed
// and the client refetches it.
const noPolling = {
  selector: 'Property[key.name="refetchInterval"], Property[key.value="refetchInterval"]',
  message:
    'The browser never polls: refetch on the realtime event that names the change (docs/explanation/frontend.md, Realtime).',
};

// TanStack Query skips the callbacks given to mutate() once the component is
// gone, and with them what must happen for every answer.
const callbackOfMutate =
  'CallExpression[callee.property.name="mutate"] > ObjectExpression.arguments:last-child > Property[key.name=/^on(Success|Error|Settled)$/]';
const outlivesThePage =
  '/^(invalidateQueries|setQueryData|setQueriesData|removeQueries|resetQueries|cancelQueries|forget|setItem|removeItem)$/';
const noSkippedCleanUp = {
  selector: [
    `${callbackOfMutate} CallExpression[callee.property.name=${outlivesThePage}]`,
    `${callbackOfMutate} CallExpression[callee.name=/^(toast|done|writeKept)$/]`,
  ].join(', '),
  message:
    "Leaving the page skips a callback given to mutate(): do this in the mutation's own callbacks or after mutateAsync() (docs/explanation/frontend.md, Server data).",
};

export default defineConfig(
  {
    ignores: [
      'dist',
      'dist-e2e',
      'node_modules',
      'test-results',
      'playwright-report',
      'mock-public',
      'src/api/schema.gen.ts',
    ],
  },
  tseslint.configs.strictTypeChecked,
  reactHooks.configs.flat.recommended,
  {
    plugins: { sonarjs },
    languageOptions: {
      parserOptions: {
        projectService: { allowDefaultProject: ['eslint.config.js', 'scripts/*.mjs'] },
        tsconfigRootDir: import.meta.dirname,
      },
    },
    rules: {
      // AGENTS.md: one concept per file; TypeScript files stay below 400 lines.
      'max-lines': ['error', { max: 400 }],
      'max-lines-per-function': ['error', { max: 80, skipBlankLines: true, skipComments: true }],
      // Cyclomatic, at the value of Go's cyclop (.golangci.yml).
      complexity: ['error', 15],
      'max-depth': ['error', 4],
      // More than four parameters take an object.
      'max-params': ['error', 4],
      // Cognitive, at the value of Go's gocognit (.golangci.yml).
      'sonarjs/cognitive-complexity': ['error', 20],
      // One import per module, so a list of what a file uses reads at once;
      // a type-only import of it may stand apart.
      'no-duplicate-imports': ['error', { allowSeparateTypeImports: true }],
      'no-restricted-syntax': ['error', noPolling, noSkippedCleanUp],
    },
  },
  {
    // Plain JavaScript run by Node, without Node types.
    files: ['eslint.config.js', 'scripts/**'],
    extends: [tseslint.configs.disableTypeChecked],
  },
  {
    files: ['**/*.test.{ts,tsx}', 'e2e/**'],
    rules: {
      'max-lines': ['error', { max: 700 }],
      'max-lines-per-function': 'off',
      // The tests share loaded modules within a worker (isolate: false): a
      // test file's hoisted mock misses a module an earlier file loaded, and
      // a module it loads stays mocked for the next file.
      'no-restricted-syntax': [
        'error',
        noPolling,
        {
          selector: 'CallExpression[callee.object.name="vi"][callee.property.name="mock"]',
          message:
            'Mock a module for every file in src/test/setup.ts, or hand a fake in where the code takes it (docs/explanation/frontend.md, Unit tests).',
        },
      ],
    },
  },
);
