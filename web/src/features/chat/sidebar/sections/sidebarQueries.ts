// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useMutationState, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../../api/client';
import { fail, ProblemError } from '../../../../api/problem';
import type { components } from '../../../../api/schema.gen';
import { chatKeys } from '../..';
import { defaultSections, type Section } from './sidebarLayout';

type Sidebar = components['schemas']['Sidebar'];
type Change = (sections: Section[]) => Section[];

const editKey = [...chatKeys.sidebar, 'edit'] as const;
const hiddenKey = [...chatKeys.sidebar, 'hidden'] as const;

async function fetchSidebar(): Promise<Sidebar> {
  const { data, error, response } = await api.GET('/me/sidebar');
  if (error) fail(error, response);
  return data;
}

async function storeSidebar(on: Sidebar, change: Change): Promise<Sidebar> {
  const body = {
    ...(on.updatedAt ? { updatedAt: on.updatedAt } : {}),
    sections: change(on.sections),
  };
  const { data, error, response } = await api.PUT('/me/sidebar', { body });
  if (error) fail(error, response);
  return data;
}

/** The sidebar's sections as they show: the stored ones with the changes
 * still on their way applied, so a change shows at once. */
export function useSidebarSections(): Section[] {
  const stored = useQuery({ queryKey: chatKeys.sidebar, queryFn: fetchSidebar });
  const pending = useMutationState({
    filters: { mutationKey: editKey, status: 'pending' },
    select: (m) => m.state.variables as Change,
  });
  return pending.reduce(
    (sections, change) => change(sections),
    stored.data?.sections ?? defaultSections,
  );
}

/** Changes the sidebar, stored whole (setMySidebar) on the version it was
 * made on, so the person's other devices follow. Changes go out one after
 * the other, each on the answer to the one before. When another device
 * changed the sidebar meanwhile (409), the change is made again on the
 * sidebar read anew; one that still fails is said by useSidebarError,
 * and the sidebar is read again. */
export function useEditSidebar() {
  const queryClient = useQueryClient();
  const mutation = useMutation({
    mutationKey: editKey,
    scope: { id: 'sidebar' },
    mutationFn: async (change: Change) => {
      const on = queryClient.getQueryData<Sidebar>(chatKeys.sidebar) ?? {
        sections: defaultSections,
      };
      try {
        return await storeSidebar(on, change);
      } catch (error) {
        if (!(error instanceof ProblemError) || error.status !== 409) throw error;
        const fresh = await queryClient.query({
          queryKey: chatKeys.sidebar,
          queryFn: fetchSidebar,
          staleTime: 0,
        });
        return storeSidebar(fresh, change);
      }
    },
    // The answer is the new version, and gives a new section its id.
    onSuccess: (sidebar) => {
      queryClient.setQueryData(chatKeys.sidebar, sidebar);
    },
    onError: () => queryClient.invalidateQueries({ queryKey: chatKeys.sidebar }),
  });
  return {
    edit: (change: Change) => {
      mutation.mutate(change);
    },
  };
}

/** Why the last change of the sidebar failed, wherever it was made, an
 * edit of its sections or a conversation closed or shown again (closing
 * true); null when it was stored. */
export function useSidebarError(): { error: Error; closing: boolean } | null {
  const states = useMutationState({
    filters: { mutationKey: chatKeys.sidebar },
    select: (m) => ({ state: m.state, closing: m.options.mutationKey?.at(-1) === 'hidden' }),
  });
  const last = states.at(-1);
  return last?.state.status === 'error' && last.state.error
    ? { error: last.state.error, closing: last.closing }
    : null;
}

/** Closes a direct or group conversation in the sidebar, or shows it
 * again (hideConversation, showConversation); the list refetches, as the
 * person's other devices do on channels.changed. useSidebarError says why
 * it failed. */
export function useHideConversation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationKey: hiddenKey,
    mutationFn: async ({ channelId, hidden }: { channelId: string; hidden: boolean }) => {
      const params = { params: { path: { channelId } } };
      const { error, response } = hidden
        ? await api.PUT('/channels/{channelId}/hidden', params)
        : await api.DELETE('/channels/{channelId}/hidden', params);
      if (error) fail(error, response);
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: chatKeys.mine }),
  });
}
