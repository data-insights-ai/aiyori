// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Stack, Toolbar } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { useSetRole, useUpdateGuest } from '..';
import { ErrorText } from '../../../ui/ErrorText';
import { guestUntil } from './guestDays';
import { useTimeZone } from '../../people';
import { dayIn } from '../../../ui/when';
import { GuestUntilField } from './GuestUntilField';

type User = components['schemas']['User'];

/** A guest's terms in its dialog (docs/explanation/guests.md): when its access ends, which
 * an admin moves, and making it a member, which ends the terms. A member
 * is never made a guest; it is invited as one. */
export function GuestTerms({ user }: { user: User }) {
  const { t } = useTranslation();
  const zone = useTimeZone();
  const id = useId();
  const update = useUpdateGuest();
  const role = useSetRole();
  const [day, setDay] = useState(user.guestUntil ? dayIn(new Date(user.guestUntil), zone) : '');
  const until = guestUntil(day, zone);
  return (
    <Stack gap={16}>
      <GuestUntilField id={`${id}-until`} day={day} onChange={setDay} />
      <p className="hint">{t('identity.admin.guestHint')}</p>
      <Toolbar align="end">
        <Button
          variant="secondary"
          disabled={role.isPending}
          onClick={() => {
            role.mutate({ userId: user.id, role: 'member' });
          }}
        >
          {t('identity.admin.makeMember', { name: user.displayName })}
        </Button>
        <Button
          disabled={until === undefined || update.isPending}
          onClick={() => {
            if (until) update.mutate({ userId: user.id, guestUntil: until });
          }}
        >
          {t('identity.admin.saveUntil')}
        </Button>
      </Toolbar>
      <ErrorText error={update.error ?? role.error} />
    </Stack>
  );
}
