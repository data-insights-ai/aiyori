// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useNavigate } from '@tanstack/react-router';
import { useEffect, useEffectEvent } from 'react';

import { type Channel, modalOpen, typingTarget } from '..';
import { hasUnread } from './sections';

/** The conversation `step` (1 or -1) places from the open one in the
 * sidebar's order, round the ends; with `onlyUnread` the next unread one.
 * From none open, the first (or last). */
export function stepFrom(
  order: Channel[],
  openId: string | undefined,
  step: 1 | -1,
  onlyUnread: boolean,
): Channel | undefined {
  const at = order.findIndex((c) => c.id === openId);
  for (let i = 1; i <= order.length; i++) {
    const start = at < 0 ? (step === 1 ? -1 : 0) : at;
    const c = order[(start + step * i + order.length * 2) % order.length];
    if (c && c.id !== openId && (!onlyUnread || hasUnread(c))) return c;
  }
  return undefined;
}

/** Alt+Up and Alt+Down open the previous and next conversation of the
 * sidebar, Alt+Shift+Up and Down the previous and next unread one: from
 * anywhere in the app but a text field, a select or a combobox, where the
 * keys move the caret or the choice, and never behind a modal. */
export function useConversationKeys(order: Channel[], openId: string | undefined) {
  const navigate = useNavigate();
  // The listener reads the order as it is when the key is pressed.
  const onKey = useEffectEvent((event: KeyboardEvent) => {
    if (!event.altKey || event.ctrlKey || event.metaKey || event.defaultPrevented) return;
    if (event.key !== 'ArrowUp' && event.key !== 'ArrowDown') return;
    // In a field the keys keep moving the caret and the selection.
    if (typingTarget(event.target) || modalOpen()) return;
    event.preventDefault();
    const next = stepFrom(order, openId, event.key === 'ArrowDown' ? 1 : -1, event.shiftKey);
    if (next) void navigate({ to: '/channels/$channelId', params: { channelId: next.id } });
  });
  useEffect(() => {
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('keydown', onKey);
    };
  }, []);
}
