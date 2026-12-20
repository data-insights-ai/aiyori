// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Disclosure, Stack, Switch } from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { ErrorText } from '../../../ui/ErrorText';
import { useMe } from '../../identity';
import { InvocationLog } from '../InvocationLog';
import {
  useAgentEnvelope,
  useInvocationLog,
  useOwnInvocationLog,
  useSetEnvelope,
} from '../queries';

type User = components['schemas']['User'];

/**
 * A service account's part in its dialog (docs/explanation/agents.md, "The runtime"): its
 * owner's opt-in to the invocation envelope, which with a webhook makes it
 * an outside agent people may mention where it is no member, and out
 * again, which closes its open calls there; and its invocations. The
 * opt-in is changed where the caller may (`set`); a provisioning
 * connection's account is never an agent.
 */
export function AgentEnvelopeSection({ account, set }: { account: User; set: boolean }) {
  const { t } = useTranslation();
  const me = useMe().data?.id;
  if (account.scimConnection) return null;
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

/** The owner's opt-in alone: in the dialog, and on /connect for the
 * account a tool is connected as (slot agentOptIn). */
export function OptIn({ account, set }: { account: User; set: boolean }) {
  const { t } = useTranslation();
  const id = useId();
  const envelope = useAgentEnvelope(account.id);
  const change = useSetEnvelope(account.id);
  const on = envelope.data != null;
  const outside = account.runtime === 'external';
  return (
    <>
      <Switch
        id={`${id}-envelope`}
        on={on}
        onToggle={(next) => {
          change.mutate(next);
        }}
        title={t('invocations.envelope.switch')}
        description={t(
          on && !outside ? 'invocations.envelope.needsWebhook' : 'invocations.envelope.hint',
        )}
        layout="row"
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
