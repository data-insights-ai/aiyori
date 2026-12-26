// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Notice, NoticeBody, NoticeTitle } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { saysError } from '../../../ui/failedChanges';
import { useProblemText } from '../problems';
import { DefinitionRefused } from './queries';

/** Why a definition was not stored: what does not hold, each with its
 * place, or the error as anywhere; a 409 is a limit reached. */
export function DefinitionError({ error }: { error: Error | null }) {
  const { t } = useTranslation();
  const text = useProblemText();
  if (!(error instanceof DefinitionRefused))
    return (
      <ErrorText
        error={error}
        conflict={t('templates.written.full')}
        invalid={t('templates.written.invalid')}
      />
    );
  saysError(error);
  return (
    <Notice variant="line" tone="danger">
      <NoticeTitle>{t('templates.written.refused')}</NoticeTitle>
      <NoticeBody>
        <ul>
          {error.problems.map((p) => (
            <li key={`${p.path} ${p.code}`}>
              <code>{p.path.replace(/^\/definition/, '') || '/'}</code> {text(p)}
            </li>
          ))}
        </ul>
      </NoticeBody>
    </Notice>
  );
}
