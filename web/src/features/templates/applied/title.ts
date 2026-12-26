// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { type Applied, useTemplate, useTemplates } from '../queries';
import { useTemplateTexts } from '../texts';

/** The title of the template something was applied from: one of the
 * gallery, or read by its id; for a template that is gone, that it is. */
export function useAppliedTitle(applied: Applied): string {
  const { t } = useTranslation();
  const texts = useTemplateTexts();
  const list = useTemplates();
  const listed = list.data?.pages
    .flatMap((p) => p.items)
    .find((s) => s.id === applied.templateId)?.texts;
  const one = useTemplate(applied.templateId, list.isSuccess && !listed);
  const found = listed ?? one.data?.definition.texts;
  if (found) return texts(found).title;
  return applied.source === 'written' ? t('templates.applied.goneTemplate') : applied.templateId;
}
