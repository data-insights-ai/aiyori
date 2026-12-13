// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import de from '../../i18n/locales/de.json';
import en from '../../i18n/locales/en.json';
import es from '../../i18n/locales/es.json';
import { auditActions } from './queries';

function label(texts: object, action: string): unknown {
  return action
    .split('.')
    .reduce<unknown>(
      (at, part) => (at as Record<string, unknown> | undefined)?.[part],
      (texts as { audit: { actions: object } }).audit.actions,
    );
}

test('every audit action the contract lists has a label in every language', () => {
  for (const [lang, texts] of Object.entries({ en, de, es })) {
    const missing = auditActions.filter((action) => typeof label(texts, action) !== 'string');
    expect(missing, lang).toEqual([]);
  }
});
