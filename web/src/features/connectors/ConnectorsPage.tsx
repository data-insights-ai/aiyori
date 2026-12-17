// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ScopeTabs } from '../../ui/lists/ScopeTabs';
import {
  ChannelsNote,
  useOwnAssistants,
  OneOf,
  type OwnerChoice,
  useAssistants,
} from '../assistant';
import { ConnectionPanel } from './ConnectionPanel';
import { ConnectorPanel } from './ConnectorPanel';
import { BuiltinPanels } from './builtin';
import { ServerCatalog } from './ServerCatalog';

/** /settings/connectors: the caller's accounts at built-in connectors, their own
 * connectors and sign-ins, and those of their own assistants; a channel's
 * are on its Agents tab. */
export function MyConnectorsPage() {
  const { t } = useTranslation();
  const { me, assistants } = useOwnAssistants();
  return (
    <Stack>
      <ScopeTabs scopes={['mine', 'assistant']}>
        {(scope) => {
          if (scope === 'mine')
            return (
              <Stack>
                <BuiltinPanels />
                {me && (
                  <ConnectorPanel
                    label={t('connectors.mine')}
                    note={t('connectors.mineIntro')}
                    scope="person"
                    ownerId={me.id}
                  />
                )}
                <ConnectionPanel
                  title={t('connectors.mySignIns')}
                  intro={t('connectors.mySignInsIntro')}
                  side="person"
                />
              </Stack>
            );
          return <AssistantConnectors assistants={assistants} />;
        }}
      </ScopeTabs>
      <ChannelsNote admin={false} />
    </Stack>
  );
}

/** /admin/ai/connectors: the catalog, the organization's connectors and
 * sign-ins, and every assistant's; a channel's are on its Agents tab. */
export function OrganizationConnectorsPage() {
  const { t } = useTranslation();
  const assistants = (useAssistants().data ?? []).map((a) => ({ id: a.id, name: a.displayName }));
  return (
    <Stack>
      <ScopeTabs scopes={['catalog', 'organization', 'assistant']}>
        {(scope) => {
          if (scope === 'catalog') return <ServerCatalog />;
          if (scope === 'organization')
            return (
              <Stack>
                <ConnectorPanel
                  label={t('connectors.organization')}
                  note={t('connectors.organizationIntro')}
                  scope="organization"
                />
                <ConnectionPanel
                  title={t('connectors.organizationSignIns')}
                  intro={t('connectors.organizationSignInsIntro')}
                  side="organization"
                />
              </Stack>
            );
          return <AssistantConnectors assistants={assistants} />;
        }}
      </ScopeTabs>
      <ChannelsNote admin />
    </Stack>
  );
}

/** An assistant's connectors, one assistant at a time. */
function AssistantConnectors({ assistants }: { assistants: OwnerChoice[] }) {
  const { t } = useTranslation();
  return (
    <OneOf kind="assistant" label={t('skills.assistant')} choices={assistants}>
      {(id, picker) => (
        <ConnectorPanel
          key={id}
          label={t('connectors.ofAssistant', {
            assistant: assistants.find((a) => a.id === id)?.name ?? '',
          })}
          note={t('connectors.assistantIntro')}
          scope="assistant"
          ownerId={id}
          picker={picker}
        />
      )}
    </OneOf>
  );
}
