// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  ConfirmDialog,
  EmptyState,
  Loading,
  Panel,
  RecordActions,
  RecordCard,
  RecordDetail,
  Stack,
} from '@data-insights-ai/ui';
import type { UseQueryResult } from '@tanstack/react-query';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import type { components } from '../../../api/schema.gen';
import { useClock } from '../../people/preferences';
import { useTimeZone } from '../../people';
import { zoned } from '../../../ui/when';
import { ErrorText } from '../../../ui/ErrorText';
import { useMyPasskeys, useRemovePasskey, useUserPasskeys } from './passkeyQueries';

type Passkey = components['schemas']['Passkey'];

/** The caller's passkeys, each with Remove for a lost or replaced device. */
export function MyPasskeys() {
  const passkeys = useMyPasskeys();
  return <PasskeyList passkeys={passkeys} />;
}

/** A person's passkeys for an admin, each with Remove. */
export function UserPasskeys({ userId, name }: { userId: string; name: string }) {
  const passkeys = useUserPasskeys(userId);
  return <PasskeyList passkeys={passkeys} userId={userId} name={name} />;
}

function PasskeyList({
  passkeys,
  userId,
  name,
}: {
  passkeys: UseQueryResult<Passkey[]>;
  userId?: string;
  name?: string;
}) {
  const { t } = useTranslation();
  const remove = useRemovePasskey(userId);
  const [removing, setRemoving] = useState<Passkey>();
  const date = useDate();
  return (
    <Panel title={name ? t('identity.passkeys.titleOf', { name }) : t('identity.passkeys.title')}>
      <Stack gap={16}>
        <p className="hint">
          {t(userId ? 'identity.passkeys.adminIntro' : 'identity.passkeys.intro')}
        </p>
        <ErrorText error={passkeys.error ?? remove.error} conflict={t('identity.passkeys.last')} />
        {passkeys.isPending && <Loading label={t('ui.loading')} />}
        {passkeys.data?.length === 0 && <EmptyState title={t('identity.passkeys.none')} />}
        {passkeys.data?.map((p) => (
          <RecordCard key={p.id} layout="row" title={p.name}>
            <RecordDetail>
              {p.lastUsedAt
                ? t('identity.passkeys.used', {
                    created: date.format(new Date(p.createdAt)),
                    used: date.format(new Date(p.lastUsedAt)),
                  })
                : t('identity.passkeys.created', { created: date.format(new Date(p.createdAt)) })}
            </RecordDetail>
            <RecordActions>
              <Button
                variant="secondary"
                size="sm"
                aria-label={t('identity.passkeys.remove', { name: p.name })}
                onClick={() => {
                  setRemoving(p);
                }}
              >
                {t('ui.remove')}
              </Button>
            </RecordActions>
          </RecordCard>
        ))}
      </Stack>
      <ConfirmDialog
        open={removing !== undefined}
        tone="danger"
        title={t('identity.passkeys.removeTitle', { name: removing?.name ?? '' })}
        body={t('identity.passkeys.removeBody')}
        confirmLabel={t('identity.passkeys.removeConfirm')}
        cancelLabel={t('identity.passkeys.cancel')}
        busy={remove.isPending}
        onConfirm={() => {
          if (removing)
            remove.mutate(removing.id, {
              onSettled: () => {
                setRemoving(undefined);
              },
            });
        }}
        onClose={() => {
          setRemoving(undefined);
        }}
      />
    </Panel>
  );
}

function useDate() {
  const { i18n } = useTranslation();
  const clock = useClock();
  const timeZone = useTimeZone();
  return new Intl.DateTimeFormat(regional(i18n.language), {
    dateStyle: 'medium',
    ...zoned(timeZone),
    ...clock,
  });
}
