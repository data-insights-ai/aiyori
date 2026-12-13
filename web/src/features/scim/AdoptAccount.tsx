// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Stack, TextField } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../ui/ErrorText';
import { PeoplePicker } from '../people/picker';
import { useAdopt } from './queries';

/** Hands an existing account to the provider under its id for the
 * person, so the provider's create of the address finds it instead of a
 * conflict: no account is ever linked by its address alone. */
export function AdoptAccount({ providerId }: { providerId: string }) {
  const { t } = useTranslation();
  const adopt = useAdopt(providerId);
  const [people, setPeople] = useState<string[]>([]);
  const [externalId, setExternalId] = useState('');
  const userId = people.at(-1);
  return (
    <Stack gap={12}>
      <h3>{t('scim.adopt')}</h3>
      <p>{t('scim.adoptBody')}</p>
      <PeoplePicker
        id="scim-adopt-person"
        label={t('scim.adoptPerson')}
        values={userId ? [userId] : []}
        onChange={setPeople}
        peopleOnly
      />
      <TextField
        id="scim-adopt-external"
        label={t('scim.externalId')}
        hint={t('scim.externalIdHint')}
        value={externalId}
        maxLength={255}
        mono
        onChange={(event) => {
          setExternalId(event.target.value);
        }}
      />
      <div>
        <Button
          disabled={!userId || externalId.trim() === '' || adopt.isPending}
          onClick={() => {
            if (userId) adopt.mutate({ userId, externalId: externalId.trim() });
          }}
        >
          {t('scim.adoptSubmit')}
        </Button>
      </div>
      {adopt.isSuccess && <p role="status">{t('scim.adopted')}</p>}
      <ErrorText error={adopt.error} conflict={t('scim.adoptConflict')} />
    </Stack>
  );
}
