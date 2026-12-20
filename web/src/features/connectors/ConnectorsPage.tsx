// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ScopeTabs } from '../../ui/lists/ScopeTabs';
import { ChannelsNote } from '../assistant';
import { ConnectionPanel } from './ConnectionPanel';
import { BuiltinPanels } from './builtin';
import { ServerCatalog } from './ServerCatalog';

/** /settings/connectors: the caller's accounts at built-in connectors and
 * their sign-ins. Which connectors agents use is in the rules for agents:
 * one's own under Settings → AI, a channel's in its details, an agent's
 * in its dialog. */
export function MyConnectorsPage() {
  const { t } = useTranslation();
  return (
    <Stack>
      <BuiltinPanels />
      <ConnectionPanel
        title={t('connectors.mySignIns')}
        intro={t('connectors.mySignInsIntro')}
        side="person"
      />
      <ChannelsNote admin={false} />
    </Stack>
  );
}

/** /admin/ai/connectors: the catalog and the organization's sign-ins.
 * Which connectors agents use is in the rules for agents. */
export function OrganizationConnectorsPage() {
  const { t } = useTranslation();
  return (
    <Stack>
      <ScopeTabs scopes={['catalog', 'organization']}>
        {(scope) =>
          scope === 'catalog' ? (
            <ServerCatalog />
          ) : (
            <ConnectionPanel
              title={t('connectors.organizationSignIns')}
              intro={t('connectors.organizationSignInsIntro')}
              side="organization"
            />
          )
        }
      </ScopeTabs>
      <ChannelsNote admin />
    </Stack>
  );
}
