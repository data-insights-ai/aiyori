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
export function Capabilities({ assistantId }: { assistantId: string }) {
  const { t } = useTranslation();
  const [channelId, setChannelId] = useState('');
  const channels = (useMyChannels().data ?? []).filter(
    (c) => c.kind !== 'direct' && !c.encrypted && c.name,
  );
  const view = useAssistantCapabilities(assistantId, channelId || undefined);
  return (
    <Stack gap={16}>
      <Select
        id={`${assistantId}-capabilities-where`}
        label={t('assistants.capabilities.where')}
        value={channelId}
        onChange={(event) => {
          setChannelId(event.target.value);
        }}
      >
        <option value="">{t('assistants.capabilities.direct')}</option>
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

function Setup({ view }: { view: components['schemas']['AssistantCapabilities'] }) {
  const { t } = useTranslation();
  const accounts = (c: components['schemas']['CapabilityConnector']) =>
    c.accounts.map((a) => a.account || t('assistants.capabilities.signedIn')).join(', ');
  return (
    <Stack gap={16}>
      <Group title={t('assistants.capabilities.aiyori')}>
        {view.aiyoriRules.map((r) => (
          // The API's text is English, for API and MCP callers; the page
          // says the rule in the reader's language.
          <Fact key={r.id} label={t(`assistants.capabilities.rule.${r.id}`)}>
            {t(`assistants.capabilities.ruleText.${r.id}`)}
          </Fact>
        ))}
      </Group>
      <Group title={t('assistants.capabilities.instructions')}>
        <Fact label={t('assistants.capabilities.organization')}>
          {view.organizationInstructions.present
            ? t('assistants.capabilities.orgPresent')
            : t('assistants.capabilities.orgAbsent')}
        </Fact>
        <Fact label={t('assistants.form.instructions')} wide>
          {view.instructions || t('assistants.capabilities.none')}
        </Fact>
      </Group>
      <Group title={t('assistants.capabilities.switches')}>
        {view.switches.map((s) => (
          <Fact key={s.name} label={t(`assistants.form.${s.name}`)}>
            <Why reason={s.reason} />
          </Fact>
        ))}
      </Group>
      {!view.withheld.includes('skills') && (
        <Group title={t('assistants.capabilities.skills')} empty={view.skills.length === 0}>
          {view.skills.map((s) => (
            <Fact key={s.id} label={s.name}>
              <Why reason={s.reason} detail={t(`assistants.capabilities.scope.${s.scope}`)} />
            </Fact>
          ))}
        </Group>
      )}
      <Group title={t('assistants.capabilities.connectors')} empty={view.connectors.length === 0}>
        {view.connectors.map((c) => (
          <Fact key={c.serverId} label={c.title}>
            <Why reason={c.reason} detail={accounts(c)} />
          </Fact>
        ))}
      </Group>
      <Group title={t('assistants.capabilities.rules')} empty={view.rules.length === 0}>
        {view.rules.map((r, i) => (
          // A rule of a scope the caller does not manage comes without its
          // name: it is labelled by the tools it applies to.
          <Fact
            key={r.id ?? `${r.scope}-${String(i)}`}
            label={r.name ?? (r.tools.join(', ') || t('assistants.capabilities.everyTool'))}
          >
            <Why
              reason={r.reason}
              detail={[
                t(`assistants.capabilities.action.${r.action}`),
                r.level && t(`trust.level.${r.level}`),
                t(`assistants.capabilities.scope.${r.scope}`),
              ]
                .filter(Boolean)
                .join(' · ')}
            />
          </Fact>
        ))}
      </Group>
      {view.withheld.length > 0 && <p>{t('assistants.capabilities.withheld')}</p>}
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
        <p>{t('assistants.capabilities.none')}</p>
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
        {t(`assistants.capabilities.reason.${reason}`)}
      </StatusPill>
      {detail ? ` ${detail}` : null}
    </>
  );
}
