// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api, everyPage } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { type Problem, type Template, templateKeys } from '../queries';

export type Definition = components['schemas']['AgentTemplateDefinition'];
export type TemplateScope = components['schemas']['AgentTemplateScope'];
export type DraftRequest = components['schemas']['AgentTemplateDraftRequest'];

/** A definition the server would refuse, with what is wrong with it. */
export class DefinitionRefused extends Error {
  constructor(readonly problems: readonly Problem[]) {
    super('the definition does not hold');
  }
}

// The contract takes a definition as any JSON object and checks it itself.
const asBody = (definition: object) => definition as Record<string, never>;

/** Checks a definition first, so that what is wrong is said in the
 * reader's language and at its place. */
async function check(definition: object) {
  const { data, error, response } = await api.POST('/agent-template-validations', {
    body: { definition: asBody(definition) },
  });
  if (error) fail(error, response);
  if (!data.valid) throw new DefinitionRefused(data.problems);
}

/** Refetches what shows a written template: the gallery and the previews. */
function useRefresh() {
  const client = useQueryClient();
  return () =>
    Promise.all([
      client.invalidateQueries({ queryKey: templateKeys.gallery }),
      client.invalidateQueries({ queryKey: templateKeys.previews }),
    ]);
}

/** Stores a definition, a file's or a draft's, as a template. */
export function useCreateTemplate() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async ({ scope, definition }: { scope: TemplateScope; definition: object }) => {
      await check(definition);
      const { data, error, response } = await api.POST('/agent-templates', {
        body: { scope, definition: asBody(definition) },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

/** Changes a written template from the version read; a 409 means someone
 * else changed it meanwhile. */
export function useUpdateTemplate(id: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (change: {
      version: number;
      definition: Definition;
      scope?: TemplateScope;
    }) => {
      await check(change.definition);
      const { data, error, response } = await api.PUT('/agent-templates/{templateId}', {
        params: { path: { templateId: id } },
        body: { ...change, definition: asBody(change.definition) },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

/** Deletes a written template; what was applied from it stays. */
export function useDeleteTemplate(template: Template) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async () => {
      const { error, response } = await api.DELETE('/agent-templates/{templateId}', {
        params: { path: { templateId: template.id } },
      });
      if (error) fail(error, response);
    },
    onSuccess: refresh,
  });
}

/** Makes a definition from an agent and what is chosen around it, without
 * storing it. */
export function useDraftTemplate() {
  return useMutation({
    mutationFn: async (body: DraftRequest) => {
      const { data, error, response } = await api.POST('/agent-template-drafts', { body });
      if (error) fail(error, response);
      return data.definition;
    },
  });
}

/** What a template can take along: something with an id and a name. */
export interface Choice {
  id: string;
  name: string;
}

/** The skills of the agent. */
export function useAgentSkills(agentId: string) {
  return useQuery({
    queryKey: [...templateKeys.setup, agentId, 'skills'],
    queryFn: async (): Promise<Choice[]> => {
      const { data, error, response } = await api.GET('/skills', {
        params: { query: { scope: 'agent', ownerId: agentId } },
      });
      if (error) fail(error, response);
      return data.items;
    },
    staleTime: 0,
  });
}

/** The workflows a template can take along: a channel's, or those of the
 * caller's own that start the agent. */
export function useAgentWorkflows(agentId: string, channelId?: string) {
  return useQuery({
    queryKey: [...templateKeys.setup, agentId, 'workflows', channelId ?? 'own'],
    enabled: channelId !== '',
    queryFn: async (): Promise<Choice[]> => {
      const all = await everyPage(async (at) => {
        const { data, error, response } = await api.GET('/workflows', {
          params: {
            query: { limit: 200, ...at, ...(channelId ? { channelId } : { scope: 'person' }) },
          },
        });
        if (error) fail(error, response);
        return data;
      });
      return all.filter(
        (w) =>
          w.scope !== 'workspace' &&
          (channelId !== undefined || JSON.stringify(w.definition).includes(agentId)),
      );
    },
    staleTime: 0,
  });
}

/** The documents of a channel, every page of them. */
export function useChannelDocuments(channelId: string) {
  return useQuery({
    queryKey: [...templateKeys.setup, 'documents', channelId],
    enabled: channelId !== '',
    queryFn: async (): Promise<Choice[]> => {
      const all = await everyPage(async (at) => {
        const { data, error, response } = await api.GET('/channels/{channelId}/documents', {
          params: { path: { channelId }, query: { limit: 200, ...at } },
        });
        if (error) fail(error, response);
        return data;
      });
      return all.map((d) => ({ id: d.id, name: d.title }));
    },
    staleTime: 0,
  });
}
