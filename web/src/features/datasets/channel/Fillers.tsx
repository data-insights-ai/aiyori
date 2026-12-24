// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Notice,
  NoticeAction,
  NoticeBody,
  NoticeText,
  NoticeTitle,
} from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import { ErrorText } from '../../../ui/ErrorText';
import { useNames } from '../../people/directory';
import { type DataSet, useAgreeToReaders } from '../queries';
import { useAudienceText } from '../useAudienceText';

/** The workflows that fill a data set: whose rights and
 * connections they use, and each that was detached, whose owner agrees here
 * to who reads what it writes. */
export function Fillers({ dataSet }: { dataSet: DataSet }) {
  const { t, i18n } = useTranslation();
  const nameOf = useNames();
  const sees = useAudienceText();
  const agree = useAgreeToReaders(dataSet);
  const all = dataSet.workflows ?? [];
  const attached = all.filter((w) => w.attached);
  const owners = [...new Set(attached.flatMap((w) => w.ownerId ?? []))].map(nameOf);
  const names = new Intl.ListFormat(regional(i18n.language), { type: 'conjunction' }).format(
    owners,
  );
  return (
    <>
      {attached.length > 0 && (
        <p className="hint">{t('dataSets.fillers', { count: attached.length, names })}</p>
      )}
      {all
        .filter((w) => !w.attached)
        .map((w) => (
          <Notice key={w.workflowId} tone="warn">
            <NoticeText>
              <NoticeTitle>{t('dataSets.agree.detached')}</NoticeTitle>
              <NoticeBody>{t('dataSets.agree.readers', { who: sees(dataSet) })}</NoticeBody>
            </NoticeText>
            <NoticeAction>
              <Button
                size="sm"
                loading={agree.isPending && agree.variables === w.workflowId}
                onClick={() => {
                  agree.mutate(w.workflowId);
                }}
              >
                {t('dataSets.agree.readersAction')}
              </Button>
            </NoticeAction>
          </Notice>
        ))}
      <ErrorText
        error={agree.error}
        forbidden={t('dataSets.agree.notOwner')}
        conflict={t('dataSets.agree.changed')}
      />
    </>
  );
}
