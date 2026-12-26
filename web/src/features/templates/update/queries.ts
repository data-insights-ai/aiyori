// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { plainOnly } from '../../chat';
import { type Applied, type Template, channelsIn, refreshed, templateKeys } from '../queries';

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

/** The channels the texts the update writes go into: those the written
 * parts are in, and those chosen or created by the template that they
 * name. A part that is removed and a membership bring no text. */
function channelsWritten(applied: Applied, template: Template, body: Update, parts: UpdatePart[]) {
  const written = parts
    .filter((p) => p.writes && p.state !== 'removed' && p.after.kind !== 'membership')
    .map((p) => p.after);
  const text = JSON.stringify(written);
  const created = applied.parts.filter((p) => p.kind === 'channel').map((p) => p.id);
  const chosen = channelsIn(template.definition.parameters ?? [], {
    ...applied.values,
    ...body.values,
  });
  const named = [...chosen, ...created].filter((id) => text.includes(id));
  return new Set([...named, ...written.flatMap((p) => p.channelId ?? [])]);
}

/** The ids whose part the preview shows in state. The preview passes over
 * a tick whose part someone put back or removed since; updating refuses
 * it. */
const still = (ids: string[] | undefined, preview: UpdatePreview, state: UpdatePart['state']) =>
  (ids ?? []).filter((id) => preview.parts.some((p) => p.id === id && p.state === state));

/** Updates with body as the preview showed it: the version and the
 * digests of the skills it writes, so what changed since is refused. */
export function useUpdateApplied(applied: Applied, template: Template) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async ({ body, preview }: { body: Update; preview: UpdatePreview }) => {
      // Its texts go into these channels, which may have been encrypted since.
      for (const id of channelsWritten(applied, template, body, preview.parts))
        await plainOnly(client, id);
      const overwrite = still(body.overwrite, preview, 'edited');
      const restore = still(body.restore, preview, 'gone');
      const skillDigests = preview.parts.flatMap(({ after, writes }) =>
        writes && after.skill ? [{ part: after.part, digest: after.skill.digest }] : [],
      );
      const { data, error, response } = await api.POST(
        '/applied-agent-templates/{appliedId}/updates',
        {
          params: { path: { appliedId: applied.id } },
          body: {
            ...(body.values ? { values: body.values } : {}),
            ...(overwrite.length > 0 ? { overwrite } : {}),
            ...(restore.length > 0 ? { restore } : {}),
            templateVersion: preview.templateVersion,
            ...(skillDigests.length > 0 ? { skillDigests } : {}),
          },
        },
      );
      if (error) fail(error, response);
      return data;
    },
    // Also after a refusal: what it was refused for shows in the preview.
    onSettled: () => refreshed(client),
  });
}
