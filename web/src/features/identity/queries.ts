// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  type Query,
  type QueryClient,
  keepPreviousData,
  queryOptions,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';

import { api, searchPage } from '../../api/client';
import { useSettled } from '../../ui/settled';
import type { components } from '../../api/schema.gen';
import { fail, isSignInAgain, nobodySignedIn } from '../../api/problem';
import { endAccount } from './accountTime';
import { confirmItsYou, freshly } from './confirm';
import { restartRealtime } from '../../realtime/source';
import { ceremonies } from './webauthn';

export const identityKeys = {
  all: ['identity'] as const,
  me: ['identity', 'me'] as const,
  /** The person's preferences (`people/preferences/queries.ts`). */
  preferences: ['identity', 'preferences'] as const,
  sessions: ['identity', 'sessions'] as const,
  /** A person's passkeys: the caller's (mine) or one person's for an admin. */
  passkeys: ['identity', 'passkeys'] as const,
  users: ['identity', 'users'] as const,
  directory: ['identity', 'directory'] as const,
  /** The invitations that can still be accepted, for admins (invites.changed). */
  invites: ['identity', 'invites'] as const,
};

// The keys of the sub-features' queries live here, beside identity's own, so
// that realtime.ts invalidates them without loading the sub-features' pages
// into the first load.
export const keyKeys = {
  scopes: [...identityKeys.all, 'api-key-scopes'] as const,
  mine: [...identityKeys.all, 'api-keys'] as const,
  /** Every service account's keys (api_keys.changed). */
  ofAccounts: [...identityKeys.all, 'service-account-keys'] as const,
  ofAccount: (userId: string) => [...identityKeys.all, 'service-account-keys', userId] as const,
};

export const signOnKeys = {
  all: ['identity', 'signOn'] as const,
  options: ['identity', 'signOn', 'options'] as const,
  // How the join page's invitation is accepted; the page holds one token,
  // which stays out of the key.
  invite: ['identity', 'signOn', 'invite'] as const,
  providers: ['identity', 'signOn', 'providers'] as const,
  rules: ['identity', 'signOn', 'rules'] as const,
  emergency: ['identity', 'signOn', 'emergency'] as const,
  links: ['identity', 'signOn', 'links'] as const,
};

export const myExternalAgentKeys = [...identityKeys.all, 'my-service-accounts'] as const;

export const connectKeys = {
  request: (id: string) => [...identityKeys.all, 'oauth-request', id] as const,
  /** The connected tools' requests waiting for the person (owner_access.changed). */
  ownerAccess: [...identityKeys.all, 'owner-access-requests'] as const,
};

/** The signed-in person, or null when nobody is signed in; shared with route guards. */
export const meQuery = queryOptions({
  queryKey: identityKeys.me,
  queryFn: async () => {
    const { data, error, response } = await api.GET('/me');
    if (nobodySignedIn(error, response)) return null;
    if (error) fail(error, response);
    return data;
  },
});

/** The signed-in person, or null when nobody is signed in. */
export function useMe() {
  return useQuery(meQuery);
}

/** Whether the signed-in person is a guest (docs/explanation/guests.md): it reads only its
 * channels and sees only the people in them, so its app leaves out what
 * the server would refuse it (browsing channels, the directory, groups).
 * It reads the person the signed-in frame loaded and fetches nothing. */
export function useIsGuest() {
  return useQuery({ ...meQuery, enabled: false }).data?.role === 'guest';
}

/** Whether the signed-in person holds the compliance role (legal holds). */
export function useIsCompliance() {
  return useQuery({ ...meQuery, enabled: false }).data?.role === 'compliance';
}

export function useSessions() {
  return useQuery({
    queryKey: identityKeys.sessions,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/me/sessions');
      if (error) fail(error, response);
      return data.items;
    },
  });
}

type Kind = components['schemas']['Kind'];
type Role = components['schemas']['Role'];
type InviteRequest = components['schemas']['InviteRequest'];

/** The most characters an account search sends (listUsers' q). */
export const maxUserSearch = 100;

/** The accounts by name whose name or address holds `text`, of `kind`
 * and `role` when given, `size` at a time (listUsers, for admins); the
 * search goes out once typing pauses. */
export function useUserPages(text: string, kind?: Kind, size = 25, role?: Role) {
  const q = useSettled(text.trim());
  const query = useInfiniteQuery({
    queryKey: [...identityKeys.users, q, kind ?? '', size, role ?? ''],
    initialPageParam: undefined as string | undefined,
    placeholderData: keepPreviousData,
    queryFn: async ({ pageParam }) => {
      const { data, error, response } = await api.GET('/users', {
        params: {
          query: {
            limit: size,
            ...searchPage(q, pageParam),
            ...(kind === undefined ? {} : { kind }),
            ...(role === undefined ? {} : { role }),
          },
        },
      });
      if (error) fail(error, response);
      return data;
    },
    getNextPageParam: (page) => page.nextCursor,
  });
  return { ...query, searched: q };
}

// What features keep of the account outside the query cache (a quote in
// the composer, a notice only its author sees): each registers how to drop
// it, so identity needs no import of theirs.
const forgetters = new Set<(signedIn: boolean) => void>();

/** Registers how a feature drops what it keeps of the signed-in account
 * outside the query cache; forgetAccount calls it, with signedIn true when
 * someone just signed in (rather than out, or their session ended). */
export function onForgetAccount(forget: (signedIn: boolean) => void) {
  forgetters.add(forget);
}

/** Forgets everything the page holds of the account that was signed in,
 * once another one is or none: queries never go stale on their own
 * (staleTime Infinity) and their keys do not name the caller, so a cached
 * private channel would otherwise show to the next person in this tab.
 * Drops every query, change and feature store but who is signed in, which keepMe leaves as it is
 * (a session that ended shows sign-in) and otherwise refetches as the new
 * caller, and reconnects realtime as them. A query something still shows
 * (the preferences and the workspace above the router) is reset instead
 * of dropped: dropped, it would leave its observer on a query the cache no
 * longer holds, deaf to every later change, such as a new theme. */
export async function forgetAccount(queryClient: QueryClient, keepMe = false) {
  endAccount();
  await queryClient.cancelQueries();
  // A change started as the previous account must not write into the new
  // one's cache, nor resume once online under the new one's cookie.
  queryClient.getMutationCache().clear();
  for (const forget of forgetters) forget(!keepMe);
  const notMe = (query: Query) =>
    JSON.stringify(query.queryKey) !== JSON.stringify(identityKeys.me);
  queryClient.removeQueries({ predicate: (q) => notMe(q) && q.getObserversCount() === 0 });
  restartRealtime();
  await queryClient.resetQueries({ predicate: (q) => notMe(q) && q.getObserversCount() > 0 });
  if (!keepMe) await queryClient.resetQueries({ queryKey: identityKeys.me, exact: true });
}

/** Clears what the page holds of the previous account (forgetAccount). */
function useReset() {
  const queryClient = useQueryClient();
  return () => forgetAccount(queryClient);
}

/** After signing out or deleting one's account: nobody is signed in now.
 * RequireSignedIn then shows sign-in, which unmounts the account's pages,
 * and only after that forgets the rest (forgetAccount), so no page still
 * on screen fetches as nobody. */
export function useSignedOut() {
  const queryClient = useQueryClient();
  return async () => {
    endAccount();
    await queryClient.cancelQueries();
    queryClient.setQueryData(identityKeys.me, null);
  };
}

type WebAuthnJSON = components['schemas']['WebAuthnJSON'];
type Problem = { status: number; title: string };
type Result<T> =
  | { data: T; error?: never; response: Response }
  | { data?: never; error: Problem; response: Response };

/** A passkey ceremony: the server's options, the browser's passkey, the
 * server's answer to it. */
async function passkeyCeremony<T>(
  begin: Promise<Result<{ ceremonyId: string; options: WebAuthnJSON }>>,
  passkey: (options: WebAuthnJSON) => Promise<WebAuthnJSON>,
  finish: (body: { ceremonyId: string; credential: WebAuthnJSON }) => Promise<Result<T>>,
): Promise<T> {
  const begun = await begin;
  if (begun.error) fail(begun.error, begun.response);
  const credential = await passkey(begun.data.options);
  const done = await finish({ ceremonyId: begun.data.ceremonyId, credential });
  if (done.error) fail(done.error, done.response);
  return done.data;
}

export function useSignIn() {
  const reset = useReset();
  return useMutation({
    mutationFn: () =>
      passkeyCeremony(
        api.POST('/login/options'),
        (options) => ceremonies.getPasskey(options),
        (body) => api.POST('/login', { body }),
      ),
    onSuccess: reset,
  });
}

/** Confirms with a passkey that the signed-in person is who they are
 * (beginLogin's confirm): the server takes only their own passkeys and
 * replaces the session with a fresh one, so nothing of the page changes
 * hands. */
export function useConfirmSignIn() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () =>
      passkeyCeremony(
        api.POST('/login/options', { body: { confirm: true } }),
        (options) => ceremonies.getPasskey(options),
        (body) => api.POST('/login', { body }),
      ),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: identityKeys.sessions }),
  });
}

/** Signs in as a demo account with one click, on a demo instance only. */
export function useDemoVisit() {
  const reset = useReset();
  return useMutation({
    mutationFn: async () => {
      const { data, error, response } = await api.POST('/demo/visits');
      if (error) fail(error, response);
      return data;
    },
    onSuccess: reset,
  });
}

export interface JoinInput {
  token: string;
  displayName: string;
  passkeyName: string;
}

export function useJoin() {
  const reset = useReset();
  return useMutation({
    mutationFn: (body: JoinInput) =>
      passkeyCeremony(
        api.POST('/registration/options', { body }),
        (options) => ceremonies.createPasskey(options),
        (answer) => api.POST('/registration', { body: answer }),
      ),
    onSuccess: reset,
  });
}

export function useRevokeSession() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (sessionId: string) => {
      const { error, response } = await api.DELETE('/me/sessions/{sessionId}', {
        params: { path: { sessionId } },
      });
      if (error) fail(error, response);
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: identityKeys.sessions }),
  });
}

/** Disables (true) or enables (false) an account; the list refetches. */
export function useSetDisabled() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ userId, disabled }: { userId: string; disabled: boolean }) => {
      const path = disabled ? '/users/{userId}/disable' : '/users/{userId}/enable';
      const { data, error, response } = await api.POST(path, { params: { path: { userId } } });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: identityKeys.users }),
  });
}

/** Invites everyone of rows at once; the answer has a link or a problem
 * per row. A guest's row names its channels and end. Rows refused for a
 * stale session (an admin or compliance role) are sent once more after
 * the person confirmed who they are; on cancel, or when that fails, they
 * keep their problem. */
export function useInvites() {
  return useMutation({
    mutationFn: async (items: InviteRequest[]) => {
      const invite = async (rows: InviteRequest[]) => {
        const { data, error, response } = await api.POST('/invites', { body: { items: rows } });
        if (error) fail(error, response);
        return data.items;
      };
      const results = await invite(items);
      const stale = results.flatMap((row, i) =>
        row.problem && isSignInAgain(row.problem) ? [i] : [],
      );
      if (stale.length === 0 || !(await confirmItsYou())) return results;
      // Each link is in one answer alone, so a failure here keeps the first.
      const again = await invite(items.filter((_, i) => stale.includes(i))).catch(() => []);
      return results.map((row, i) => (stale.includes(i) ? (again[stale.indexOf(i)] ?? row) : row));
    },
  });
}

/** Changes an account's role; the list refetches. */
export function useSetRole() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ userId, role }: { userId: string; role: Role }) => {
      const { data, error, response } = await freshly(() =>
        api.PUT('/users/{userId}/role', {
          params: { path: { userId } },
          body: { role },
        }),
      );
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: identityKeys.users }),
  });
}

/** Sets when a guest's access ends; the list refetches. */
export function useUpdateGuest() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ userId, guestUntil }: { userId: string; guestUntil: string }) => {
      const { data, error, response } = await api.PATCH('/users/{userId}/guest', {
        params: { path: { userId } },
        body: { guestUntil },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: identityKeys.users }),
  });
}

/** Enabled accounts whose name, a word of it, or address starts with `q`,
 * names that start with it first; for pickers and mentions. The previous
 * matches stay while the next search runs, so a list does not flicker. */
export function useDirectorySearch(q: string, limit = 20) {
  return useQuery({
    queryKey: [...identityKeys.all, 'directory', 'search', q, limit] as const,
    enabled: q !== '',
    placeholderData: keepPreviousData,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/directory', {
        params: { query: { q, limit } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}
