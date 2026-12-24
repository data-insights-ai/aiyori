// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  keepPreviousData,
  type QueryClient,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { useSettled } from '../../../ui/settled';
import { plainOnly } from '../../chat';
import { sameAccount } from '../../identity';
import { type Workflow, workflowKeys } from '../queries';
import type { Home } from './context';
import type { Definition } from './draft';

export type WorkflowRequest = components['schemas']['WorkflowRequest'];

/** A channel's workflow says what is done and written there, so it is the
 * channel's text (plainOnly). */
async function plainHome(client: QueryClient, { channelId }: WorkflowRequest) {
  if (channelId) await plainOnly(client, channelId);
}

/**
 * validateWorkflow on the draft once typing pauses: its problems by
 * field and what the policy allows whoever writes it. The answer of the
 * draft before stays while the next is asked, so the marks do not
 * flicker.
 */
export function useValidation(request: WorkflowRequest | undefined) {
  const body = useSettled(request ? JSON.stringify(request) : '');
  return useQuery({
    queryKey: [...workflowKeys.all, 'validation', body],
    enabled: body !== '',
    queryFn: async ({ client }) => {
      const draft = JSON.parse(body) as WorkflowRequest;
      await plainHome(client, draft);
      const { data, error, response } = await api.POST('/workflow-validations', { body: draft });
      if (error) fail(error, response);
      return data;
    },
    placeholderData: keepPreviousData,
  });
}

type WorkflowProblem = components['schemas']['WorkflowProblem'];

/** A problem in the reader's language, by its code and params; the
 * server's English message for a code a later release added. A reference
 * comes in braces, as it is written. */
export function useProblemText() {
  const { t, i18n } = useTranslation();
  return (p: WorkflowProblem) => {
    const key = `workflows.problem.${p.code}`;
    if (!i18n.exists(key)) return p.message;
    const params = p.params ?? {};
    return t(key, {
      ...params,
      ...(typeof params.ref === 'string' ? { ref: `{{${params.ref}}}` } : {}),
      open: '{{',
      close: '}}',
    });
  };
}

/** Whether saving `definition` writes a new version of `workflow`: it
 * differs from the version read. Such a save makes the saver the owner,
 * a rename does not (updateWorkflow). */
export function changesDefinition(workflow: Workflow, definition: Definition): boolean {
  return JSON.stringify(definition) !== JSON.stringify(workflow.definition);
}

/** Creates the workflow, or changes `workflow` from its version on. */
async function store(workflow: Workflow | undefined, request: WorkflowRequest): Promise<Workflow> {
  if (!workflow) {
    const { data, error, response } = await api.POST('/workflows', { body: request });
    if (error) fail(error, response);
    return data;
  }
  const { data, error, response } = await api.PATCH('/workflows/{workflowId}', {
    params: { path: { workflowId: workflow.id } },
    body: {
      version: workflow.version,
      name: request.name,
      ...(changesDefinition(workflow, request.definition)
        ? { definition: request.definition }
        : {}),
    },
  });
  if (error) fail(error, response);
  return data;
}

/** Creates the workflow, or changes `workflow` from the version read,
 * sending its definition only when it changed: a 409 of type
 * version-stale when someone changed it meanwhile, name-taken for a name
 * another workflow of the channel has. `onStored` gets what was sent and
 * what is stored now, also when the page that saved is gone. */
export function useSaveWorkflow(
  workflow: Workflow | undefined,
  onStored: (sent: WorkflowRequest, saved: Workflow) => void,
) {
  const client = useQueryClient();
  return useMutation({
    // Kept drafts are the next account's once this one signed out.
    mutationFn: async (request: WorkflowRequest) => {
      await plainHome(client, request);
      return sameAccount(store(workflow, request));
    },
    onSuccess: (saved, sent) => {
      // The builder drops its draft at once and reads the saved version.
      client.setQueryData(workflowKeys.workflow(saved.id), saved);
      onStored(sent, saved);
      return Promise.all([
        // A workspace workflow is on the lists of every labelled channel.
        client.invalidateQueries({
          queryKey:
            saved.scope === 'channel' && saved.channelId
              ? workflowKeys.channel(saved.channelId)
              : workflowKeys.channels,
        }),
        client.invalidateQueries({ queryKey: workflowKeys.workflow(saved.id) }),
        client.invalidateQueries({ queryKey: workflowKeys.overview }),
        client.invalidateQueries({ queryKey: workflowKeys.own }),
      ]);
    },
  });
}

/** A workflow as stored: the builder's, and the one a draft that met a
 * conflict reloads (`enabled: false`, fetched when asked). */
export function useStoredWorkflow(workflowId: string | undefined, enabled = false) {
  return useQuery({
    queryKey: workflowKeys.workflow(workflowId ?? ''),
    enabled,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/workflows/{workflowId}', {
        params: { path: { workflowId: workflowId ?? '' } },
      });
      if (error) fail(error, response);
      return data;
    },
  });
}

/** The workflows one at `home` may start: those of its channel (the
 * workspace's that run there among them), the caller's own or the
 * workspace's, whose trigger is a command of one place. */
export function useStartable(home: Home) {
  const { scope, channelId } = home;
  // Under the lists' keys, so what makes them stale does this too.
  const list = {
    channel: workflowKeys.channel(channelId ?? ''),
    person: workflowKeys.own,
    workspace: workflowKeys.overview,
  }[scope];
  return useQuery({
    queryKey: [...list, 'startable'],
    queryFn: async () => {
      const items: Workflow[] = [];
      let cursor: string | undefined;
      do {
        const { data, error, response } = await api.GET('/workflows', {
          params: {
            query: {
              ...(scope === 'channel' && channelId ? { channelId } : { scope }),
              ...(cursor ? { cursor } : {}),
            },
          },
        });
        if (error) fail(error, response);
        items.push(...data.items);
        cursor = data.nextCursor;
      } while (cursor);
      return items.filter(
        ({ definition: { trigger } }) => trigger.kind === 'command' && trigger.everywhere !== true,
      );
    },
  });
}
