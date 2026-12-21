// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Fact, FactList, Select, Stack, StatusPill } from '@data-insights-ai/ui';
import { type ReactNode, useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { useMyChannels } from '../../chat';
import { ErrorText } from '../../../ui/ErrorText';
import { useAssistantCapabilities } from '../queries';

type Reason = components['schemas']['CapabilityReason'];

/** What an assistant can do when the caller asks it, directly or
 * mentioned in one of their channels: Aiyori's rules, the instructions,
 * its switches, skills, connectors and rules, each with why it applies or
 * not. Only the caller's own accounts show; another person sees theirs. */
export function Capabilities({ agentId }: { agentId: string }) {
  const { t } = useTranslation();
  const [channelId, setChannelId] = useState('');
  const channels = (useMyChannels().data ?? []).filter(
    (c) => c.kind !== 'direct' && !c.encrypted && c.name,
  );
  const view = useAssistantCapabilities(agentId, channelId || undefined);
  return (
    <Stack gap={16}>
      <Select
        id={`${agentId}-capabilities-where`}
        label={t('agents.capabilities.where')}
        value={channelId}
        onChange={(event) => {
          setChannelId(event.target.value);
        }}
      >
        <option value="">{t('agents.capabilities.direct')}</option>
        {channels.map((c) => (
          <option key={c.id} value={c.id}>
            {`#${c.name ?? ''}`}
          </option>
        ))}
      </Select>
      <ErrorText error={view.error} />
      {view.data && <Setup view={view.data} />}
    </Stack>
  );
}

function Setup({ view }: { view: components['schemas']['HostedAgentCapabilities'] }) {
  const { t } = useTranslation();
  const accounts = (c: components['schemas']['CapabilityConnector']) =>
    c.accounts.map((a) => a.account || t('agents.capabilities.signedIn')).join(', ');
  return (
    <Stack gap={16}>
      <Group title={t('agents.capabilities.aiyori')}>
        {view.aiyoriRules.map((r) => (
          // The API's text is English, for API and MCP callers; the page
          // says the rule in the reader's language.
          <Fact key={r.id} label={t(`agents.capabilities.rule.${r.id}`)}>
            {t(`agents.capabilities.ruleText.${r.id}`)}
          </Fact>
        ))}
      </Group>
      <Group title={t('agents.capabilities.instructions')}>
        <Fact label={t('agents.capabilities.organization')}>
          {view.organizationInstructions.present
            ? t('agents.capabilities.orgPresent')
            : t('agents.capabilities.orgAbsent')}
        </Fact>
        <Fact label={t('agents.form.instructions')} wide>
          {view.instructions || t('agents.capabilities.none')}
        </Fact>
      </Group>
      <Group title={t('agents.capabilities.switches')}>
        {view.switches.map((s) => (
          <Fact key={s.name} label={t(`agents.form.${s.name}`)}>
            <Why reason={s.reason} />
          </Fact>
        ))}
      </Group>
      {!view.withheld.includes('skills') && (
        <Group title={t('agents.capabilities.skills')} empty={view.skills.length === 0}>
          {view.skills.map((s) => (
            <Fact key={s.id} label={s.name}>
              <Why reason={s.reason} detail={t(`agents.capabilities.scope.${s.scope}`)} />
            </Fact>
          ))}
        </Group>
      )}
      <Group title={t('agents.capabilities.connectors')} empty={view.connectors.length === 0}>
        {view.connectors.map((c) => (
          <Fact key={c.serverId} label={c.title}>
            <Why reason={c.reason} detail={accounts(c)} />
          </Fact>
        ))}
      </Group>
      <Group title={t('agents.capabilities.rules')} empty={view.rules.length === 0}>
        {view.rules.map((r, i) => (
          // A rule of a scope the caller does not manage comes without its
          // name: it is labelled by the tools it applies to.
          <Fact
            key={r.id ?? `${r.scope}-${String(i)}`}
            label={r.name ?? (r.tools.join(', ') || t('agents.capabilities.everyTool'))}
          >
            <Why
              reason={r.reason}
              detail={[
                t(`agents.capabilities.action.${r.action}`),
                r.level && t(`trust.level.${r.level}`),
                t(`agents.capabilities.scope.${r.scope}`),
              ]
                .filter(Boolean)
                .join(' · ')}
            />
          </Fact>
        ))}
      </Group>
      {view.withheld.length > 0 && <p>{t('agents.capabilities.withheld')}</p>}
    </Stack>
  );
}

function Group({
  title,
  empty = false,
  children,
}: {
  title: string;
  empty?: boolean;
  children: ReactNode;
}) {
  const { t } = useTranslation();
  return (
    <section>
      <h4>{title}</h4>
      {empty ? (
        <p>{t('agents.capabilities.none')}</p>
      ) : (
        <FactList layout="rows">{children}</FactList>
      )}
    </section>
  );
}

/** Whether an item applies, and why not, with what tells it apart. */
function Why({ reason, detail }: { reason: Reason; detail?: string }) {
  const { t } = useTranslation();
  return (
    <>
      <StatusPill tone={reason === 'active' ? 'ok' : 'neutral'}>
        {t(`agents.capabilities.reason.${reason}`)}
      </StatusPill>
      {detail ? ` ${detail}` : null}
    </>
  );
}
