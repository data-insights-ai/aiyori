// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Fact, FactList, Panel, Stack, Toolbar } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import {
  BearerTokenFact,
  BearerTokenField,
  bearerTokenOf,
  IssuedSecret,
  noBearerEdit,
} from '../../integrations';
import type { Workflow } from '../queries';
import {
  useConfirmCalls,
  useRotateSigningSecret,
  useRotateWebhookToken,
  useSetBearerToken,
  useWorkflowEndpoints,
} from './queries';

const triggerOf = (w: Workflow) => (w.definition as { trigger?: { kind?: string } }).trigger?.kind;

/**
 * A workflow's webhook URL and the URLs it calls, for its managers: a new
 * URL or signing secret (each shown once), a bearer token per URL, and
 * the confirmation, in this browser session, that lets a version an API
 * key wrote call out (docs/explanation/workflows.md, "Autonomy"). Nothing for a workflow that
 * neither hears a webhook nor calls out.
 */
export function WorkflowEndpoints({ workflow }: { workflow: Workflow }) {
  const { t } = useTranslation();
  const endpoints = useWorkflowEndpoints(workflow);
  const token = useRotateWebhookToken(workflow);
  const secret = useRotateSigningSecret(workflow);
  const confirm = useConfirmCalls(workflow);
  const hook = triggerOf(workflow) === 'webhook';
  const e = endpoints.data;
  if (!workflow.manageable || !e || (!hook && e.calls.length === 0)) return null;
  return (
    <Panel title={t('workflows.endpoints.title')} heading={3}>
      <Stack gap={12}>
        {hook && (
          <FactList layout="stacked">
            <Fact label={t('workflows.endpoints.webhookUrl')}>
              {e.webhookUrl ?? t('workflows.endpoints.noWebhookUrl')}
            </Fact>
          </FactList>
        )}
        {e.calls.length > 0 && (
          <>
            <p>
              {t(
                e.callsConfirmed
                  ? 'workflows.endpoints.confirmed'
                  : 'workflows.endpoints.unconfirmed',
              )}
            </p>
            {e.calls.map((c) => (
              <CallUrl key={c.url} workflow={workflow} url={c.url} set={c.bearerTokenSet} />
            ))}
          </>
        )}
        {token.data && <IssuedSecret name={workflow.name} url={token.data.url} />}
        {secret.data && <IssuedSecret name={workflow.name} signing={secret.data.signingSecret} />}
        <Toolbar>
          <Action shown={hook} label={t('workflows.endpoints.newToken')} mutation={token} />
          <Action
            shown={e.calls.length > 0}
            label={t('workflows.endpoints.newSecret')}
            mutation={secret}
          />
          <Action
            shown={e.calls.length > 0 && !e.callsConfirmed}
            label={t('workflows.endpoints.confirm')}
            mutation={{
              isPending: confirm.isPending,
              // The version whose URLs the panel shows, never a later one.
              mutate: () => {
                confirm.mutate(e.version);
              },
            }}
            primary
          />
        </Toolbar>
        <ErrorText
          error={token.error ?? secret.error ?? confirm.error}
          forbidden={t('workflows.endpoints.onlyOwner')}
          conflict={t('workflows.endpoints.conflict')}
        />
      </Stack>
    </Panel>
  );
}

/** A button of the panel that runs its mutation; nothing when not shown. */
function Action({
  shown,
  label,
  mutation,
  primary = false,
}: {
  shown: boolean;
  label: string;
  mutation: { isPending: boolean; mutate: () => void };
  primary?: boolean;
}) {
  if (!shown) return null;
  return (
    <Button
      variant={primary ? 'primary' : 'secondary'}
      size="sm"
      loading={mutation.isPending}
      onClick={() => {
        mutation.mutate();
      }}
    >
      {label}
    </Button>
  );
}

/** One URL the workflow calls, with its bearer token. */
function CallUrl({ workflow, url, set }: { workflow: Workflow; url: string; set: boolean }) {
  const { t } = useTranslation();
  const id = useId();
  const save = useSetBearerToken(workflow);
  const [edit, setEdit] = useState(noBearerEdit);
  const bearerToken = bearerTokenOf(edit);
  return (
    <Stack gap={8}>
      <FactList layout="stacked">
        <Fact label={t('workflows.endpoints.callUrl')}>
          <code>{url}</code>
        </Fact>
        <BearerTokenFact set={set} />
      </FactList>
      <BearerTokenField id={id} set={set} urlChanged={false} value={edit} onChange={setEdit} />
      <Toolbar>
        <Button
          variant="secondary"
          size="sm"
          loading={save.isPending}
          disabled={bearerToken === undefined}
          onClick={() => {
            if (bearerToken === undefined) return;
            save.mutate(
              { url, bearerToken },
              {
                onSuccess: () => {
                  setEdit(noBearerEdit);
                },
              },
            );
          }}
        >
          {t('workflows.endpoints.saveBearer', { url })}
        </Button>
      </Toolbar>
      <ErrorText error={save.error} />
    </Stack>
  );
}
