// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { keepPreviousData, useMutation, useQueries, useQuery } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { googleKeys } from '..';

export type MyMail = components['schemas']['MyMail'];
export type ReplyDraft = components['schemas']['MyMailComposed'];
type Outgoing = components['schemas']['MyMailOutgoing'];

const myMailKeys = {
  // Under the connections, so the person's own grant changing refreshes it;
  // the organization's changing refreshes them too (realtime.ts).
  connection: [...googleKeys.reads, 'my-mail'] as const,
  search: (q: string) => [...googleKeys.reads, 'my-mail', 'search', q] as const,
  text: (id: string) => [...googleKeys.reads, 'my-mail', 'text', id] as const,
};

/** Whether the caller's own mail is read, and reply drafts put into
 * their Gmail: they granted it, or the organization does as a fallback. */
export function useMyMailConnection() {
  return useQuery({
    queryKey: myMailKeys.connection,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/my-mail');
      if (error) fail(error, response);
      return data;
    },
  }).data;
}

/** Whether the caller's own mail is read. */
export function useHasMyMail(): boolean {
  return useMyMailConnection()?.connected === true;
}

/** Whether the caller may put a reply to one of their mails into their
 * Gmail as a draft. */
export function useHasReplyDrafts(): boolean {
  const c = useMyMailConnection();
  return c?.connected === true && c.drafts;
}

/** Puts the caller's reply to one of their mails into their Gmail as a
 * draft, which they open and send there. */
export function useCreateReplyDraft(mailId: string) {
  return useMutation({
    mutationFn: async (reply: Pick<Outgoing, 'text' | 'replyAll'>) => {
      const { data, error, response } = await api.POST('/my-mail/drafts', {
        body: { ...reply, mailId },
      });
      if (error) fail(error, response);
      return data;
    },
  });
}

/** The caller's mails Gmail's query q finds, newest first. */
export function useMyMailSearch(q: string) {
  return useQuery({
    queryKey: myMailKeys.search(q),
    placeholderData: keepPreviousData,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/my-mail/messages', {
        params: { query: q === '' ? {} : { q } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** The query of one of the caller's mails with its text. */
function textQuery(id: string) {
  return {
    queryKey: myMailKeys.text(id),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/my-mail/messages/{mailId}', {
        params: { path: { mailId: id } },
      });
      if (error) fail(error, response);
      return data;
    },
  };
}

/** One of the caller's mails with its text, once one is chosen. */
export function useMyMailText(id: string | undefined) {
  return useQuery({ ...textQuery(id ?? ''), enabled: id !== undefined });
}

/** Several of the caller's mails, each once read. */
export function useMyMails(ids: readonly string[]): (MyMail | undefined)[] {
  return useQueries({ queries: ids.map(textQuery) }).map((q) => q.data?.mail);
}
