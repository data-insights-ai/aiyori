// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Panel,
  RecordActions,
  RecordCard,
  RecordDetail,
  Stack,
  StatusPill,
} from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { useMe } from '../../identity';
import { ErrorText } from '../../../ui/ErrorText';
import { useNames } from '../../people/directory';
import type { Person } from '../crypto';
import { useVerifyPerson } from '..';
import './encryption.css';

/** The people in the group: the reader as You, everyone else with their
 * key's fingerprint, or warned of when this device holds no key for them
 * (it cannot check their devices). */
export function GroupPeople({
  people,
  known,
  changed = new Set(),
}: {
  people: string[];
  known: Map<string, Person>;
  /** People whose key changed: the warning above says so, not a pill. */
  changed?: Set<string>;
}) {
  const { t } = useTranslation();
  const names = useNames();
  const me = useMe().data?.id;
  const verify = useVerifyPerson();
  return (
    <Panel title={t('encryption.tab.people')} heading={3}>
      <Stack gap={8}>
        <ErrorText error={verify.error} />
        {people.map((userId) => {
          const p = known.get(userId);
          return (
            <RecordCard key={userId} layout="row" title={names(userId)}>
              <RecordDetail>
                {userId === me ? (
                  t('encryption.tab.you')
                ) : p ? (
                  <code className="sealed-fingerprint">{p.fingerprint}</code>
                ) : (
                  <StatusPill tone="warn">{t('encryption.tab.unknownKey')}</StatusPill>
                )}
              </RecordDetail>
              {p && userId !== me && (
                <RecordActions>
                  {changed.has(userId) ? (
                    <StatusPill tone="warn">{t('encryption.tab.keyChanged')}</StatusPill>
                  ) : p.verified ? (
                    <StatusPill tone="ok">{t('encryption.tab.compared')}</StatusPill>
                  ) : (
                    <Button
                      variant="secondary"
                      size="sm"
                      aria-label={t('encryption.tab.markComparedFor', { name: names(userId) })}
                      onClick={() => {
                        verify.mutate({ userId, fingerprint: p.fingerprint });
                      }}
                    >
                      {t('encryption.tab.markCompared')}
                    </Button>
                  )}
                </RecordActions>
              )}
            </RecordCard>
          );
        })}
      </Stack>
    </Panel>
  );
}
