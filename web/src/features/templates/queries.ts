// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useRef } from 'react';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';

// assistant-template.changed makes the gallery and each template stale,
// applied-assistant-template.changed the applied templates (realtime.ts).
export const templateKeys = {
  all: ['templates'] as const,
  /** The gallery and each template's definition. */
  gallery: ['templates', 'gallery'] as const,
  template: (id: string) => ['templates', 'gallery', id] as const,
  /** What applying would create, for one set of values. */
  preview: (body: Application) => ['templates', 'preview', body] as const,
  /** The applied templates: their list and each one. */
  applied: ['templates', 'applied'] as const,
  appliedOne: (id: string) => ['templates', 'applied', id] as const,
};

export type TemplateSummary = components['schemas']['AssistantTemplateSummary'];
export type TemplateTexts = components['schemas']['AssistantTemplateTexts'];
export type Template = components['schemas']['AssistantTemplate'];
export type Parameter = components['schemas']['AssistantTemplateParameter'];
export type Application = components['schemas']['AssistantTemplateApplication'];
export type AssistantChoice = components['schemas']['AssistantTemplateAssistantChoice'];
export type Preview = components['schemas']['AssistantTemplatePreview'];
export type PreviewPart = components['schemas']['AssistantTemplatePreviewPart'];
export type Problem = components['schemas']['AssistantTemplateProblem'];
export type Applied = components['schemas']['AppliedAssistantTemplate'];

/** The shipped templates, with their texts in each language. */
export function useTemplates() {
  return useQuery({
    queryKey: templateKeys.gallery,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/assistant-templates');
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** One template with its definition: its parameters and parts. */
export function useTemplate(id: string) {
  return useQuery({
    queryKey: templateKeys.template(id),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/assistant-templates/{templateId}', {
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
      const { data, error, response } = await api.POST('/assistant-template-previews', { body });
      if (error) fail(error, response);
      return data;
    },
    // The previous preview stays while the next one loads, so the column
    // does not jump with each value.
    placeholderData: (previous) => previous,
  });
}

/** Applies a template. A retry of the same body sends the same
 * Idempotency-Key, so a dropped answer never applies it twice; another
 * body gets a new key. */
export function useApply() {
  const queryClient = useQueryClient();
  const last = useRef<{ body: string; key: string } | null>(null);
  return useMutation({
    mutationFn: async (body: Application) => {
      const text = JSON.stringify(body);
      if (last.current?.body !== text) last.current = { body: text, key: crypto.randomUUID() };
      const { data, error, response } = await api.POST('/applied-assistant-templates', {
        body,
        params: { header: { 'Idempotency-Key': last.current.key } },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: templateKeys.applied }),
  });
}

/** Removes an applied template, taking back what it created; with
 * `keepAssistant` an assistant it created stays enabled. The answer says
 * what became of each part. */
export function useRemoveApplied(id: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (keepAssistant: boolean) => {
      const { data, error, response } = await api.DELETE(
        '/applied-assistant-templates/{appliedId}',
        {
          params: { path: { appliedId: id }, query: { keepAssistant } },
        },
      );
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: templateKeys.applied }),
  });
}

export type Removal = components['schemas']['AppliedAssistantTemplateRemoval'];

/** The applied templates the caller owns or applied, and for an admin the
 * organization's, newest first, a page at a time. */
export function useAppliedTemplates() {
  return useInfiniteQuery({
    queryKey: templateKeys.applied,
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }) => {
      const { data, error, response } = await api.GET('/applied-assistant-templates', {
        params: { query: pageParam ? { cursor: pageParam } : {} },
      });
      if (error) fail(error, response);
      return data;
    },
    getNextPageParam: (page) => page.nextCursor,
  });
}
