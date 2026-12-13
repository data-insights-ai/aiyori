// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { Collection, useCreating } from '../../../ui/lists/collection';
import { KeyList } from './KeyList';
import { useCreateMyKey, useMyKeys, useRevokeMyKey } from './keyQueries';
import { NewKeyDialog } from './NewKeyDialog';
import { useMe } from '..';

/** The person's own API keys, for scripts and AI agents acting for them:
 * "New key" creates one and shows its token once; each row opens its key. */
export function ApiKeysPage() {
  const { t } = useTranslation();
  const me = useMe();
  const keys = useMyKeys();
  const create = useCreateMyKey();
  const revoke = useRevokeMyKey();
  const creating = useCreating();
  return (
    <Stack gap={16}>
      <Collection
        title={t('identity.keys.listTitle')}
        note={t('identity.keys.intro')}
        newLabel={t('identity.keys.newTitle')}
        onNew={() => {
          create.reset();
          creating.start();
        }}
      >
        <KeyList keys={keys} revoke={revoke} />
      </Collection>
      {creating.opened && (
        <NewKeyDialog create={create} role={me.data?.role ?? 'member'} onClose={creating.close} />
      )}
    </Stack>
  );
}
