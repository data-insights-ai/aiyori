// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ChoiceGroup, Disclosure, Stack } from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { useMe } from '../../identity';
import type { ExternalAgentRef } from '../../slots';
import { InvocationLog } from '../InvocationLog';
import {
  type AgentAskers,
  useAgentEnvelope,
  useInvocationLog,
  useOwnInvocationLog,
  useSetEnvelope,
} from '../queries';

/**
 * An outside agent's part in its dialog (docs/explanation/agents.md, "The runtime"): its
 * owner's choice of who may ask it where it is no member, which with a
 * webhook makes it askable for them, nobody or a narrower choice closing
 * its open calls there; and its invocations. The opt-in is changed
 * where the caller may (`set`).
 */
export function AgentEnvelopeSection({
  account,
  set,
}: {
  account: ExternalAgentRef;
  set: boolean;
}) {
  const { t } = useTranslation();
  const me = useMe().data?.id;
  // The owner reads their agent's log; an admin who is not its owner
  // reads it in the admins' log.
  const own = account.ownerId === undefined || account.ownerId === me;
  return (
    <Stack gap={16}>
      <h3>{t('invocations.envelope.title')}</h3>
      <OptIn account={account} set={set} />
      <Disclosure
        title={t('invocations.envelope.log', { name: account.displayName })}
        headingLevel={3}
      >
        {own ? <OwnLog agentId={account.id} /> : <AdminLog agentId={account.id} />}
      </Disclosure>
    </Stack>
  );
}

/** Who may ask a person's agent, and the organization's. */
const personsChoices: readonly AgentAskers[] = ['nobody', 'owner', 'members'];
const organizationsChoices: readonly AgentAskers[] = ['nobody', 'everyone'];

/** The owner's choice of who may ask the agent where it is no member,
 * which is its opt-in to the envelope: in the dialog, and on /connect for
 * the account a tool is connected as (slot agentOptIn). Each option says
 * its rule; one the server holds is the one shown. */
export function OptIn({ account, set }: { account: ExternalAgentRef; set: boolean }) {
  const { t } = useTranslation();
  const id = useId();
  const me = useMe().data?.id;
  const envelope = useAgentEnvelope(account.id);
  const change = useSetEnvelope(account.id);
  const chosen: AgentAskers = envelope.data?.askers ?? 'nobody';
  const persons = account.ownerId !== undefined;
  // The owner reads "me"; an admin who sees a person's agent, its owner.
  const whose = persons && account.ownerId !== me ? 'others.' : '';
  return (
    <>
      <ChoiceGroup
        legend={t('invocations.envelope.legend')}
        name={`${id}-askers`}
        appearance="list"
        value={chosen}
        options={(persons ? personsChoices : organizationsChoices).map((value) => ({
          value,
          label: t(`invocations.envelope.askers.${whose}${value}`),
          description: t(`invocations.envelope.askers.${whose}${value}Rule`),
        }))}
        onChange={(next) => {
          change.mutate(next as AgentAskers);
        }}
        hint={t(
          chosen !== 'nobody' && !account.askable
            ? 'invocations.envelope.needsWebhook'
            : 'invocations.envelope.hint',
        )}
        disabled={!set || envelope.isPending || change.isPending}
      />
      <ErrorText error={envelope.error ?? change.error} />
    </>
  );
}

function OwnLog({ agentId }: { agentId: string }) {
  const { t } = useTranslation();
  return (
    <InvocationLog
      label={t('invocations.log.label')}
      log={useOwnInvocationLog(agentId)}
      showAgent={false}
    />
  );
}

function AdminLog({ agentId }: { agentId: string }) {
  const { t } = useTranslation();
  return (
    <InvocationLog
      label={t('invocations.log.label')}
      log={useInvocationLog(agentId)}
      showAgent={false}
    />
  );
}
