// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  type QueryClient,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';
import { useRef } from 'react';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';
import { plainOnly } from '../chat';

// agent-template.changed makes the gallery and each template stale,
// applied-agent-template.changed the applied templates (realtime.ts).
export const templateKeys = {
  all: ['templates'] as const,
  /** The gallery with each template's definition and the policy. */
  gallery: ['templates', 'gallery'] as const,
  list: ['templates', 'gallery', 'list'] as const,
  template: (id: string) => ['templates', 'gallery', 'one', id] as const,
  previews: ['templates', 'preview'] as const,
  /** What applying would create, for one set of values. */
  preview: (body: Application) => ['templates', 'preview', body] as const,
  /** The applied templates: their list and each one. */
  applied: ['templates', 'applied'] as const,
  appliedOne: (id: string) => ['templates', 'applied', id] as const,
  /** What an agent has that a template can take along. */
  setup: ['templates', 'setup'] as const,
  /** The admins' policy. */
  policy: ['templates', 'gallery', 'policy'] as const,
};

export type TemplateSummary = components['schemas']['AgentTemplateSummary'];
export type TemplateTexts = components['schemas']['AgentTemplateTexts'];
export type Template = components['schemas']['AgentTemplate'];
export type Parameter = components['schemas']['AgentTemplateParameter'];
export type Application = components['schemas']['AgentTemplateApplication'];
export type AssistantChoice = components['schemas']['AgentTemplateAgentChoice'];
export type Preview = components['schemas']['AgentTemplatePreview'];
export type PreviewPart = components['schemas']['AgentTemplatePreviewPart'];
export type Problem = components['schemas']['AgentTemplateProblem'];
export type Applied = components['schemas']['AppliedAgentTemplate'];

/** A list read a page at a time. */
function usePages<T extends { nextCursor?: string }>(
  queryKey: readonly string[],
  read: (query: { cursor?: string }) => Promise<T>,
) {
  return useInfiniteQuery({
    queryKey,
    initialPageParam: {},
    queryFn: ({ pageParam }) => read(pageParam),
    getNextPageParam: ({ nextCursor }) => (nextCursor ? { cursor: nextCursor } : undefined),
  });
}

export type Viewer = components['schemas']['AgentTemplateViewer'];

/** The templates the caller is offered, the shipped ones first, then the
 * written ones, newest first, a page at a time. */
export function useTemplates() {
  return usePages(templateKeys.list, async (query) => {
    const { data, error, response } = await api.GET('/agent-templates', { params: { query } });
    if (error) fail(error, response);
    return data;
  });
}

/** What the policy lets the caller do, once the gallery is read. */
export function useViewer(): Viewer | undefined {
  return useTemplates().data?.pages[0]?.viewer;
}

/** One template with its definition: its parameters and parts. */
export function useTemplate(id: string, enabled = true) {
  return useQuery({
    enabled,
    queryKey: templateKeys.template(id),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/agent-templates/{templateId}', {
        params: { path: { templateId: id } },
      });
      if (error) fail(error, response);
      return data;
    },
  });
}

/** What applying with `body` would create; it writes nothing, so it is a
 * read, made again for each settled set of values. */
export function usePreview(body: Application | undefined) {
  return useQuery({
    queryKey: templateKeys.preview(body ?? ({} as Application)),
    enabled: body !== undefined,
    queryFn: async () => {
      if (!body) throw new Error('no values');
      const { data, error, response } = await api.POST('/agent-template-previews', { body });
      if (error) fail(error, response);
      return data;
    },
    // What the parts name (a channel, an assistant, a right) changes
    // without an event of the templates, so none is kept.
    staleTime: 0,
    gcTime: 0,
    // The previous preview stays while the next one loads, so the column
    // does not jump with each value.
    placeholderData: (previous) => previous,
  });
}

/** The channels a template's values name. */
export const channelsIn = (parameters: readonly Parameter[], values: Application['values']) =>
  parameters
    .filter((p) => p.type === 'channel' || p.type === 'channels')
    .flatMap((p) => values[p.name])
    .filter((id): id is string => typeof id === 'string' && id !== '');

/** Applying and removing change what exists, so what applying would create. */
export const refreshed = (client: QueryClient) =>
  Promise.all([
    client.invalidateQueries({ queryKey: templateKeys.applied }),
    client.invalidateQueries({ queryKey: templateKeys.previews }),
  ]);

/** Applies the template with `parameters`. A retry of the same body sends the same
 * Idempotency-Key, so a dropped answer never applies it twice; another
 * body gets a new key. */
export function useApply(parameters: readonly Parameter[]) {
  const queryClient = useQueryClient();
  const last = useRef<{ body: string; key: string } | null>(null);
  return useMutation({
    mutationFn: async (body: Application) => {
      // Its texts go into the channels chosen.
      for (const id of channelsIn(parameters, body.values)) await plainOnly(queryClient, id);
      const text = JSON.stringify(body);
      if (last.current?.body !== text) last.current = { body: text, key: crypto.randomUUID() };
      const { data, error, response } = await api.POST('/applied-agent-templates', {
        body,
        params: { header: { 'Idempotency-Key': last.current.key } },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => refreshed(queryClient),
  });
}

export type InviteResult = components['schemas']['InviteResult'];

/** The guests of one channel part: its index and their addresses. */
export type ChannelGuests = components['schemas']['AppliedAgentTemplateGuests']['channels'][number];

/** The guests a preview lists, by their channel part. They come from the
 * preview, as a retried apply is answered without them. */
export function guestsOf(preview: Preview): ChannelGuests[] {
  return preview.parts.flatMap(({ part, channel }) =>
    channel && channel.guests.length > 0 ? [{ part, addresses: channel.guests }] : [],
  );
}

/** Invites the guests of an applied template's channels: applying's last
 * step, which only an admin's browser session may do. It is one call for
 * all channels, as a second invitation of an address revokes the first.
 * The answer holds each link once. */
export function useInviteGuests() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, channels }: { id: string; channels: ChannelGuests[] }) => {
      const { data, error, response } = await api.POST(
        '/applied-agent-templates/{appliedId}/guest-invitations',
        { params: { path: { appliedId: id } }, body: { channels } },
      );
      if (error) fail(error, response);
      return data.items;
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: templateKeys.applied }),
  });
}

/** Removes an applied template, taking back what it created; with
 * `keepAgent` an assistant it created stays enabled, with
 * `archiveChannels` the channels it created are archived. The answer says
 * what became of each part. */
export function useRemoveApplied(id: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (query: { keepAgent: boolean; archiveChannels: boolean }) => {
      const { data, error, response } = await api.DELETE('/applied-agent-templates/{appliedId}', {
        params: { path: { appliedId: id }, query },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => refreshed(queryClient),
  });
}

export type Removal = components['schemas']['AppliedAgentTemplateRemoval'];

/** The applied templates the caller owns or applied, and for an admin the
 * organization's, newest first, a page at a time. */
export function useAppliedTemplates() {
  return usePages(templateKeys.applied, async (query) => {
    const { data, error, response } = await api.GET('/applied-agent-templates', {
      params: { query },
    });
    if (error) fail(error, response);
    return data;
  });
}
