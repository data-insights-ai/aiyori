// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { refreshed, templateKeys } from '../queries';

export type Update = components['schemas']['AppliedAgentTemplateUpdate'];
export type UpdatePreview = components['schemas']['AppliedAgentTemplateUpdatePreview'];
export type UpdatePart = components['schemas']['AppliedAgentTemplateUpdatePart'];
export type PartContent = components['schemas']['AppliedAgentTemplatePartContent'];

/** What updating with body would do to each part; it writes nothing.
 * Like a preview of applying it is never kept, and the last one stays
 * while the next loads. */
export function useUpdatePreview(id: string, body: Update) {
  return useQuery({
    queryKey: [...templateKeys.previews, 'update', id, body],
    queryFn: async () => {
      const { data, error, response } = await api.POST(
        '/applied-agent-templates/{appliedId}/update-previews',
        { params: { path: { appliedId: id } }, body },
      );
      if (error) fail(error, response);
      return data;
    },
    staleTime: 0,
    gcTime: 0,
    placeholderData: (previous) => previous,
  });
}

/** Updates with body as the preview showed it: the version and the
 * digests of the skills it writes, so what changed since is refused. */
export function useUpdateApplied(id: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async ({ body, preview }: { body: Update; preview: UpdatePreview }) => {
      const skillDigests = preview.parts.flatMap(({ after, writes }) =>
        writes && after.skill ? [{ part: after.part, digest: after.skill.digest }] : [],
      );
      const { data, error, response } = await api.POST(
        '/applied-agent-templates/{appliedId}/updates',
        {
          params: { path: { appliedId: id } },
          body: {
            ...body,
            templateVersion: preview.templateVersion,
            ...(skillDigests.length > 0 ? { skillDigests } : {}),
          },
        },
      );
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => refreshed(client),
  });
}
