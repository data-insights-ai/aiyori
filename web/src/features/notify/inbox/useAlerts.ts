// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { toast } from '@data-insights-ai/ui';
import { useQueryClient } from '@tanstack/react-query';
import { useNavigate } from '@tanstack/react-router';
import { useCallback, useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';

import { pushShowsSilently } from '../../../app/platform';
import { alertOptions } from '../../../worker/rules';
import { readsNewest, useMyChannels } from '../../chat';
import { useMyThreads } from '../../chat/threads';
import { planAlert } from './alertPlan';
import { chimeOnce, unlockChime } from './chime';
import { type PushReceiver, slot } from '../../slots';
import {
  placeOf,
  useConversationName,
  useDescribe,
  type Notification as Item,
  type NotificationSettings,
  notifyKeys,
  useNotificationSettings,
  useNotifications,
} from '..';

/** One alert of the tab, shown as planAlert decides (alertPlan.ts), the
 * one place for it; key names it for the chime, once per notification.
 * A notification and a rise of a count about the same conversation or
 * thread (place) alert once (alertedOnce). */
interface Alert {
  key: string;
  place?: { id: string; by: 'notification' | 'rise' };
  title: string;
  body?: string;
  channelId?: string | undefined;
  action?: { label: string; onClick: () => void };
  pushed: boolean;
  sound: boolean;
}

/** When each place last alerted for a notification and for a rise. */
const alertedAt = { notification: new Map<string, number>(), rise: new Map<string, number>() };

/** A mention in a direct conversation or a followed thread is a
 * notification and raises the conversation's or the thread's unread count
 * too; whichever comes second within a few seconds stays quiet, so it
 * alerts once. Two notifications, or two rises, each alert. */
function alertedOnce(place: Alert['place']): boolean {
  if (!place) return true;
  const now = Date.now();
  alertedAt[place.by].set(place.id, now);
  const other = alertedAt[place.by === 'rise' ? 'notification' : 'rise'].get(place.id);
  return other === undefined || now - other > 5000;
}

function alertOf(a: Alert) {
  if (!alertedOnce(a.place)) return;
  const plan = planAlert({
    focused: document.hasFocus(),
    atNewest: readsNewest(a.channelId),
    pushed: a.pushed,
    pushSilent: pushShowsSilently(),
    permitted: typeof Notification !== 'undefined' && Notification.permission === 'granted',
    sound: a.sound,
  });
  if (plan.toast)
    toast({
      title: a.title,
      ...(a.body && { body: a.body }),
      ...(a.action && { action: a.action }),
    });
  // The tab plays the sound itself, so the browser notification is silent.
  if (plan.browser)
    new Notification(a.title, alertOptions({ body: a.body ?? '', tag: 'aiyori', silent: true }));
  if (plan.chime) chimeOnce(a.key);
}

/** Ids already seen; the first answer only fills it, so a page load
 * alerts for nothing old. */
function useFresh<T>(items: T[] | undefined, key: (item: T) => string, onFresh: (item: T) => void) {
  const seen = useRef<Set<string> | undefined>(undefined);
  useEffect(() => {
    if (!items) return;
    const first = seen.current === undefined;
    seen.current ??= new Set();
    for (const item of items) {
      const k = key(item);
      if (seen.current.has(k)) continue;
      seen.current.add(k);
      if (!first) onFresh(item);
    }
  }, [items, key, onFresh]);
}

const idOf = (n: Item) => n.id;

/** Without the delivery feature no device gets notifications by push. */
const noPush: PushReceiver = () => false;

/** Alerts while the tab is open (alertOf decides toast or browser
 * notification): one for each new notification that alerts, outside do
 * not disturb, one toast for what arrived during it once it ends, one per
 * new message where the level is all, one per direct message and thread
 * reply, which keep no notification, and one for a mention of everyone.
 * Nothing here fetches: it reads the queries realtime events refresh. */
export function useAlerts(me: string) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const describe = useDescribe(me);
  const list = useNotifications();
  const settings = useNotificationSettings();
  const receivesPush = (slot('pushReceivers')[0] ?? noPush)(settings.data?.push ?? false);
  const onNotification = (n: Item) => {
    // Reactions show in Activity and, where chosen, come by push alone.
    if (n.readAt || n.silencedBy || n.source === 'reaction') return;
    const { title, detail } = describe(n);
    alertOf({
      key: n.id,
      title,
      body: detail,
      channelId: n.channelId,
      ...(n.channelId && {
        place: { id: n.threadRootId ?? n.channelId, by: 'notification' as const },
      }),
      action: { label: t('notify.open'), onClick: () => void navigate(placeOf(n)) },
      pushed: receivesPush,
      sound: settings.data?.sound ?? true,
    });
  };
  useEffect(() => {
    alertedAt.notification.clear();
    alertedAt.rise.clear();
  }, []);
  useFresh(list.data?.items, idOf, onNotification);
  useUnlockChime();
  useHeldSummary(settings.data, list.data?.items);
  useRefreshAtChange(settings.data);
  useRiseAlerts(me, settings.data, newMessages, receivesPush);
  useRiseAlerts(me, settings.data, everyone, receivesPush);
  useRiseAlerts(me, settings.data, directMessages, receivesPush);
  useThreadAlerts(me, settings.data, receivesPush);
}

/** Unlocks the tab's sound at the first key or click of the session. */
function useUnlockChime() {
  useEffect(() => {
    const events = ['keydown', 'pointerdown'] as const;
    for (const name of events) document.addEventListener(name, unlockChime, { once: true });
    return () => {
      for (const name of events) document.removeEventListener(name, unlockChime);
    };
  }, []);
}

/** When do not disturb ends, says what arrived during it. */
function useHeldSummary(settings: NotificationSettings | undefined, items: Item[] | undefined) {
  const { t } = useTranslation();
  const was = useRef(false);
  const active = settings?.doNotDisturb.active ?? false;
  useEffect(() => {
    const ended = was.current && !active;
    was.current = active;
    const held = items?.filter((n) => !n.readAt && n.silencedBy === 'doNotDisturb').length ?? 0;
    if (ended && held > 0) toast({ title: t('notify.held', { count: held }) });
  }, [active, items, t]);
}

/** Do not disturb turns on or off at a known time; the settings are
 * fetched again then, once, rather than polled. */
function useRefreshAtChange(settings: NotificationSettings | undefined) {
  const queryClient = useQueryClient();
  const at = settings?.doNotDisturb.changesAt;
  useEffect(() => {
    if (!at) return;
    // A few seconds after the change, spread so that the tabs of everyone
    // whose hours end at nine do not all ask at nine.
    const wait = Math.max(0, new Date(at).getTime() - Date.now()) + 1000 + Math.random() * 4000;
    if (wait > 2 ** 31 - 1) return;
    const timer = setTimeout(() => {
      void queryClient.invalidateQueries({ queryKey: notifyKeys.settings });
    }, wait);
    return () => {
      clearTimeout(timer);
    };
  }, [at, queryClient]);
}

type Conversation = NonNullable<ReturnType<typeof useMyChannels>['data']>[number];

const unreadOf = (c: Conversation) => c.unreadCount ?? 0;
/** A conversation with unread messages, at the position of its newest:
 * it rises with each new message, as the count of a channel, which the
 * server does not count (ADR 0032), cannot. Edits do not move it. */
const newestUnread = (c: Conversation) => (c.unread === true ? (c.head?.lastMsgSeq ?? 0) : 0);
const broadcastsOf = (c: Conversation) => c.broadcastCount ?? 0;

/** Calls onRise for each conversation whose count rose since the last
 * answer; the first answer only sets the counts. */
function useRises(count: (c: Conversation) => number, onRise: (channelId: string) => void) {
  const mine = useMyChannels();
  const counts = useRef(new Map<string, number>());
  useEffect(() => {
    for (const c of mine.data ?? []) {
      const before = counts.current.get(c.id);
      const now = count(c);
      counts.current.set(c.id, now);
      if (before !== undefined && now > before) onRise(c.id);
    }
  }, [mine.data, count, onRise]);
}

/** The level that alerts in a conversation now: none while do not
 * disturb is on or the conversation is muted. */
function levelIn(settings: NotificationSettings | undefined, channelId: string) {
  if (!settings || settings.doNotDisturb.active) return undefined;
  const override = settings.channels.find((o) => o.channelId === channelId);
  return override?.muted ? undefined : (override?.level ?? settings.level);
}

/** A count of the channel list that alerts when it rises, where the
 * conversation's level is the one named; pushed when web push brings the
 * same alert. */
interface Rise {
  count: (c: Conversation) => number;
  level: 'all' | 'mentions';
  title: 'notify.newMessage' | 'notify.everyone' | 'notify.directMessage';
  pushed: boolean;
  /** Whether a notification about the same conversation stands for it. */
  once?: boolean;
}

/** A new message where the level is all, which push brings too. */
const newMessages: Rise = {
  count: newestUnread,
  level: 'all',
  title: 'notify.newMessage',
  pushed: true,
};

/** A direct message keeps no notification (notify.Source.Kept): a rise of
 * its conversation's unread count alerts where the level is mentions (at
 * all, the new message has alerted already), as push brings it too. */
const directMessages: Rise = {
  count: (c) => (c.kind === 'direct' ? unreadOf(c) : 0),
  level: 'mentions',
  title: 'notify.directMessage',
  pushed: true,
  once: true,
};

/** A mention of everyone (<@channel>, <@here>) is no notification: it
 * would be a row per member. The channel list
 * counts it apart (broadcastCount), and a rise alerts where the level is
 * mentions (at all, the new message has alerted already). */
const everyone: Rise = {
  count: broadcastsOf,
  level: 'mentions',
  title: 'notify.everyone',
  pushed: false,
};

/** An alert when the count rises in a conversation of that level, unless
 * it is muted or do not disturb is on (alertOf decides how). */
function useRiseAlerts(
  me: string,
  settings: NotificationSettings | undefined,
  rise: Rise,
  receivesPush: boolean,
) {
  const { t } = useTranslation();
  const where = useConversationName(me);
  const onRise = useCallback(
    (channelId: string) => {
      if (levelIn(settings, channelId) !== rise.level) return;
      alertOf({
        key: `${rise.title}:${channelId}:${String(Date.now())}`,
        title: t(rise.title, { where: where(channelId) }),
        channelId,
        ...(rise.once && { place: { id: channelId, by: 'rise' as const } }),
        pushed: rise.pushed && receivesPush,
        sound: settings?.sound ?? true,
      });
    },
    [settings, t, where, rise, receivesPush],
  );
  useRises(rise.count, onRise);
}

/** A reply in a thread the person follows keeps no notification either:
 * a rise of the thread's unread replies among the followed threads,
 * which follow their positions (ADR 0032), alerts where the
 * level is all or mentions (a reply only in its thread is no new message
 * of the conversation), as push brings it too. The first answer only sets
 * the counts. */
function useThreadAlerts(
  me: string,
  settings: NotificationSettings | undefined,
  receivesPush: boolean,
) {
  const { t } = useTranslation();
  const where = useConversationName(me);
  const threads = useMyThreads(true).data?.pages[0]?.items;
  const counts = useRef<Map<string, number> | undefined>(undefined);
  useEffect(() => {
    if (!threads) return;
    const before = counts.current;
    counts.current = new Map(threads.map((th) => [th.root.id, th.unreadCount]));
    if (!before) return;
    for (const { root, unreadCount } of threads) {
      const level = levelIn(settings, root.channelId);
      if (unreadCount <= (before.get(root.id) ?? 0) || level === 'nothing' || !level) continue;
      alertOf({
        key: `notify.threadReply:${root.id}:${String(unreadCount)}`,
        title: t('notify.threadReply', { where: where(root.channelId) }),
        channelId: root.channelId,
        place: { id: root.id, by: 'rise' },
        pushed: receivesPush,
        sound: settings?.sound ?? true,
      });
    }
  }, [threads, settings, t, where, receivesPush]);
}
