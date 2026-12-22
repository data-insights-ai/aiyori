// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Notice, NoticeAction, NoticeTitle } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ProblemError } from '../../api/problem';
import { ErrorText } from '../../ui/ErrorText';
import { saysError } from '../../ui/failedChanges';

/** Why a save of settings failed: someone changed them since they were
 * read (a 409), said with Reload, which reads them again and starts the
 * draft from them; else the error as it is. */
export function SaveProblem<S>({
  error,
  conflict,
  invalid,
  reload,
  restart,
}: {
  error: Error | null;
  conflict: string;
  invalid: string;
  reload: () => Promise<{ data?: S | undefined }>;
  /** Starts the draft anew from what was read, and forgets the error. */
  restart: (stored: S) => void;
}) {
  if (!(error instanceof ProblemError && error.status === 409)) {
    return <ErrorText error={error} invalid={invalid} />;
  }
  saysError(error);
  return (
    <ConflictNotice
      title={conflict}
      onReload={() => {
        void reload().then(({ data }) => {
          if (data) restart(data);
        });
      }}
    />
  );
}

function ConflictNotice({ title, onReload }: { title: string; onReload: () => void }) {
  const { t } = useTranslation();
  return (
    <Notice variant="line" tone="danger">
      <NoticeTitle>{title}</NoticeTitle>
      <NoticeAction>
        <Button variant="secondary" size="sm" onClick={onReload}>
          {t('workflows.limits.reload')}
        </Button>
      </NoticeAction>
    </Notice>
  );
}
