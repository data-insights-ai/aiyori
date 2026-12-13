// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type QueryClient, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useState } from 'react';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { connectionTopic, type RealtimeEvent } from '../../../realtime/contract';
import { realtimeSource } from '../../../realtime/source';
import { chatKeys } from '..';
import { connected, hide, show, stale, telling } from './watching';

export type UserStatus = components['schemas']['UserStatus'];
export type StatusRequest = components['schemas']['StatusRequest'];
export type PresenceState = components['schemas']['PresenceState'];
/** What the caller may see of a person: presence where they share a
 * conversation, status, do not disturb. */
export type Person = components['schemas']['Presence'];
type People = Record<string, Person>;

/** The people the page shows, as the server answers for the caller. The
 * fetch names them for the page's realtime connection (watchPresence), or
 * only asks before it opened (listPresence); from then on the connection
 * hears each change as the whole state (presence.states, ADR 0032), which
 * goes into this query as the answer itself: the server sent each viewer
 * only what it may see. */
function usePeopleQuery() {
  return useQuery({
    queryKey: chatKeys.presence,
    // The people shown or the connection may change while a request is on
    // its way, and an invalidation of a query without data joins the
    // request in flight: so the fetch tells again until it told what is.
    queryFn: async (): Promise<People> => {
      let people: People;
      do people = await tell();
      while (stale());
      return people;
    },
    staleTime: Infinity,
  });
}

/** Names the people shown, or only asks before the connection opened. */
async function tell(): Promise<People> {
  const { connection, people } = telling();
  if (people.length === 0) return {};
  const { data, error, response } = connection
    ? await api.PUT('/presence/watched', { body: { connectionId: connection, userIds: people } })
    : await api.GET('/presence', { params: { query: { userIds: people } } });
  if (error) fail(error, response);
  return Object.fromEntries(data.items.map((p) => [p.userId, p]));
}

let asking = false;

/** Tells the server again when the people shown or the connection
 * changed, once for all components that mounted together. */
function ask(queryClient: QueryClient) {
  if (asking) return;
  asking = true;
  queueMicrotask(() => {
    asking = false;
    if (stale()) void queryClient.invalidateQueries({ queryKey: chatKeys.presence });
  });
}

/** Names the people as shown while the component is mounted. */
function useShown(ids: readonly string[]) {
  const queryClient = useQueryClient();
  const key = [...new Set(ids.filter(Boolean))].sort().join(',');
  useEffect(() => {
    const people = key ? key.split(',') : [];
    follow(queryClient);
    for (const id of people) show(id);
    ask(queryClient);
    return () => {
      for (const id of people) hide(id);
      stopFollowing();
    };
  }, [key, queryClient]);
}

/** A person without a status that has ended: it leaves at its end by a
 * timer of its own, nothing is fetched for that. */
function useCurrent(person: Person | undefined): Person | undefined {
  const until = person?.status?.until ? Date.parse(person.status.until) : Infinity;
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!Number.isFinite(until) || until <= now) return;
    // setTimeout holds at most about 24.8 days; a later end is checked again then.
    const timer = setTimeout(
      () => {
        setNow(Date.now());
      },
      Math.min(until - Date.now(), 2 ** 31 - 1),
    );
    return () => {
      clearTimeout(timer);
    };
  }, [until, now]);
  if (!person || until > now) return person;
  return {
    userId: person.userId,
    doNotDisturb: person.doNotDisturb,
    ...(person.state && { state: person.state }),
  };
}

/** What the caller may see of a person, who is shown while the component
 * is mounted; undefined before it is known or with no id. */
export function usePerson(userId: string | undefined): Person | undefined {
  useShown(userId ? [userId] : []);
  const { data } = usePeopleQuery();
  return useCurrent(userId ? data?.[userId] : undefined);
}

/** A lookup of what the caller may see of several people, who are shown
 * while the component is mounted. */
export function useShownPeople(userIds: readonly string[]): (id: string) => Person | undefined {
  useShown(userIds);
  const { data } = usePeopleQuery();
  return (id) => data?.[id];
}

/** What the page's realtime connection says: it opened, so the people
 * shown are named for it; or how some of them stand now. */
function heard(queryClient: QueryClient, event: RealtimeEvent) {
  if (event.type === 'connection.opened') {
    connected(event.connectionId);
    ask(queryClient);
    return;
  }
  const states = event.type === 'presence.states' ? event.states : undefined;
  if (!states) return;
  queryClient.setQueryData<People>(chatKeys.presence, (old) => ({
    ...old,
    ...Object.fromEntries(states.map((p) => [p.userId, p])),
  }));
}

// One follower of the connection for the page while any component shows a
// person, whatever page or layout that is; a generation tells a follow
// that ended before the source loaded.
let following = 0;
let generation = 0;
let unfollow: (() => void) | undefined;

function follow(queryClient: QueryClient) {
  if (following++ > 0) return;
  const mine = ++generation;
  void realtimeSource().then((source) => {
    if (mine === generation)
      unfollow = source.subscribe(connectionTopic, (e) => {
        heard(queryClient, e);
      });
  });
}

function stopFollowing() {
  if (--following > 0) return;
  generation++;
  unfollow?.();
  unfollow = undefined;
}

export function useSetStatus() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: StatusRequest | undefined) => {
      const { error, response } =
        body === undefined ? await api.DELETE('/me/status') : await api.PUT('/me/status', { body });
      if (error) fail(error, response);
    },
    // The person's own state comes with the next batch too; this shows it at once.
    onSuccess: () => queryClient.invalidateQueries({ queryKey: chatKeys.presence }),
  });
}
