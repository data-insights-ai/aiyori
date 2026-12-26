// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { namesOf, textsOf } from './definitionTexts';
import type { Definition } from './queries';

const withStep = (step: object) =>
  ({
    id: 'sales',
    version: 1,
    texts: { en: { title: 'Sales', summary: 'Sells.' } },
    parts: [
      { kind: 'workflow', name: 'Ask', definition: { trigger: { kind: 'member' }, steps: [step] } },
    ],
  }) as unknown as Definition;

const said = (d: Definition) => [...textsOf(d).map((x) => x.value), ...namesOf(d, 0)];

test.each(['cells', 'fields', 'input'])(
  'under %s a person names the keys, so none of them hides its value',
  (dict) => {
    const texts = said(
      withStep({ kind: 'dataset', [dict]: { type: 'Contoso', id: 'C-17', sum: 4200, won: true } }),
    );
    expect(texts).toEqual(expect.arrayContaining(['Contoso', 'C-17', 'sum: 4200', 'won: true']));
  },
);

test('what is chosen from a list is no text, and a lone reference is a value to fill in', () => {
  const d = withStep({ kind: 'wait', mode: 'all', text: '{{params.greeting}}', minutes: 5 });
  expect(said(d)).toEqual(['Ask']);
});
