// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Toolbar } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { saveFile } from '../../../api/download';
import type { Template } from '../queries';

/** What one does with a template besides applying it: export it as the
 * file another workspace imports and, where one may, change it. */
export function TemplateActions({
  template,
  onManage,
}: {
  template: Template;
  onManage: () => void;
}) {
  const { t } = useTranslation();
  return (
    <Toolbar label={t('templates.written.actions')}>
      <Button
        type="button"
        variant="secondary"
        size="sm"
        onClick={() => {
          // Without spaces, as the server measures it: an indented one may be
          // larger than what importing takes.
          const text = JSON.stringify(template.definition);
          saveFile(
            new Blob([text], { type: 'application/json' }),
            `${template.definition.id}.json`,
          );
        }}
      >
        {t('templates.written.export')}
      </Button>
      {template.manageable && (
        <Button type="button" variant="secondary" size="sm" onClick={onManage}>
          {t('templates.written.manage')}
        </Button>
      )}
    </Toolbar>
  );
}
