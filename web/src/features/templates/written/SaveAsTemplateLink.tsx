// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import { useViewer } from '../queries';
import { writableScopes } from './ScopeChoice';

/** Opens the gallery to save an assistant as a template, on its page
 * (slot assistantActions); not for who may write none. */
export function SaveAsTemplateLink({ assistantId }: { assistantId: string }) {
  const { t } = useTranslation();
  if (writableScopes(useViewer()).length === 0) return null;
  return (
    <Button
      variant="secondary"
      size="sm"
      render={<Link to="/settings/ai/templates" search={{ from: assistantId }} />}
    >
      {t('templates.written.save')}
    </Button>
  );
}
