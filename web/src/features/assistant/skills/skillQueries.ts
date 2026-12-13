// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail, ProblemError } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { skillKeys } from '..';

export type Skill = components['schemas']['Skill'];
export type SkillScope = components['schemas']['SkillScope'];
type SkillFile = components['schemas']['SkillFile'];
type SkillProblemReason = components['schemas']['SkillProblemReason'];

/** A skill the server refused, with the reason and the file or field. */
export class SkillRefused extends ProblemError {
  constructor(
    readonly reason: SkillProblemReason,
    readonly where: string | undefined,
  ) {
    super(422, reason);
  }
}

/** The skills of a scope the caller manages: of ownerId, or of every
 * owner of the scope for an admin without it. */
export function useSkills(scope: SkillScope, ownerId?: string) {
  return useQuery({
    queryKey: skillKeys.list(scope, ownerId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/skills', {
        params: { query: { scope, ...(ownerId ? { ownerId } : {}) } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** One skill with its files and body, fetched once it is opened. */
export function useSkill(id: string, enabled: boolean) {
  return useQuery({
    queryKey: skillKeys.one(id),
    enabled,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/skills/{skillId}', {
        params: { path: { skillId: id } },
      });
      if (error) fail(error, response);
      return data;
    },
  });
}

/** What an upload holds: a folder's files or one archive. */
export type SkillUpload = { files: SkillFile[] } | { archive: string };

/** Throws a refused skill as SkillRefused with its reason, any other
 * problem as fail does. */
export function refusedOr(error: { status: number; title: string }, response: Response): never {
  if ('reason' in error && typeof error.reason === 'string')
    throw new SkillRefused(
      error.reason as SkillProblemReason,
      'where' in error && typeof error.where === 'string' ? error.where : undefined,
    );
  fail(error, response);
}

function useRefresh() {
  const queryClient = useQueryClient();
  return () => queryClient.invalidateQueries({ queryKey: skillKeys.all });
}

export function useCreateSkill() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (body: SkillUpload & { scope: SkillScope; ownerId?: string }) => {
      const { data, error, response } = await api.POST('/skills', { body });
      if (error) refusedOr(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

export function useReplaceSkillFiles(id: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (body: SkillUpload) => {
      const { data, error, response } = await api.PUT('/skills/{skillId}/files', {
        params: { path: { skillId: id } },
        body,
      });
      if (error) refusedOr(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

export function useApproveSkill(id: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (digest: string) => {
      const { data, error, response } = await api.POST('/skills/{skillId}/approval', {
        params: { path: { skillId: id } },
        body: { digest },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

export function useDeleteSkill(id: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async () => {
      const { error, response } = await api.DELETE('/skills/{skillId}', {
        params: { path: { skillId: id } },
      });
      if (error) fail(error, response);
    },
    onSuccess: refresh,
  });
}

/** A file's bytes in base64, as the contract carries them. */
export async function base64(file: Blob): Promise<string> {
  const bytes = new Uint8Array(await file.arrayBuffer());
  let binary = '';
  for (let i = 0; i < bytes.length; i += 0x8000)
    binary += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  return btoa(binary);
}

/** A folder the person chose: each file at its path in the folder, the
 * folder's own name first, which the server checks against the skill's. */
export async function folderUpload(files: File[]): Promise<SkillUpload> {
  return {
    files: await Promise.all(
      files.map(async (f) => ({
        path: f.webkitRelativePath || f.name,
        content: await base64(f),
      })),
    ),
  };
}

export async function archiveUpload(file: File): Promise<SkillUpload> {
  return { archive: await base64(file) };
}
