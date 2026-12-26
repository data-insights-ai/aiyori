// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import type { TemplateTexts } from './queries';

type ByLanguage = Partial<Record<'en' | 'de' | 'es', TemplateTexts>>;

/** A language's name in the reader's. */
export function useLanguageName() {
  const { i18n } = useTranslation();
  const names = new Intl.DisplayNames([i18n.language], { type: 'language' });
  return (language: string) => names.of(language) ?? language;
}

/** A template's texts in the reader's language; a template written in
 * fewer languages shows English, else the first it has. */
export function useTemplateTexts() {
  const { i18n } = useTranslation();
  return (texts: ByLanguage): TemplateTexts => {
    const language = i18n.language.slice(0, 2) as keyof ByLanguage;
    return texts[language] ?? texts.en ?? Object.values(texts)[0] ?? { title: '', summary: '' };
  };
}
