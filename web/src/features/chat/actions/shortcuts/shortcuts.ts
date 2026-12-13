// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The single-key shortcuts of a message, as Mattermost's: they act on the
// message that has the focus only, never the one under the pointer, so a
// key typed by mistake does nothing unseen (WCAG 2.1.4).
import { useEffect } from 'react';

import { modalOpen, typingTarget } from '../..';

/** A key, with Shift or without; `key` as KeyboardEvent.key names it. */
export interface Shortcut {
  key: string;
  shift?: boolean;
}

/** The keys of the actions on a message, as Mattermost's: the menu, the
 * help and the listener read them here. */
export const messageKeys = {
  reply: { key: 'r' },
  forward: { key: 'f', shift: true },
  follow: { key: 'f' },
  unread: { key: 'u' },
  save: { key: 's' },
  pin: { key: 'p' },
  copyText: { key: 'c' },
  copyLink: { key: 'k' },
  edit: { key: 'e' },
  delete: { key: 'Delete' },
} as const satisfies Record<string, Shortcut>;

/** One action on a message: its words, what it does, its key, and its
 * place in the "…" menu (a new group starts a divider). */
export interface Command {
  id: string;
  label: string;
  run: () => void;
  shortcut?: Shortcut;
  tone?: 'danger';
  group: number;
}

/** Each hover bar's commands, by its element: the same message may show
 * in a channel and its thread at once, each with its own bar. */
const commandsOf = new WeakMap<Element, readonly Command[]>();

/** Whether a key press is the shortcut. */
export function matches(shortcut: Shortcut | undefined, event: KeyboardEvent): boolean {
  if (!shortcut) return false;
  return (
    event.key.toLowerCase() === shortcut.key.toLowerCase() &&
    event.shiftKey === (shortcut.shift ?? false)
  );
}

/** The message a shortcut acts on: the one with the focus. */
function targetBar(): Element | null {
  const article = document.activeElement?.closest('.msg-article');
  return article?.querySelector('.msg-actions') ?? null;
}

/** A menu, picker, popover or dialog takes keys of its own: letters jump
 * between its items or type into its search. */
const ownKeys = '[role="menu"], [role="dialog"], [role="grid"], [popover]';

/** Whether a popover (the reaction picker) is open; a browser without
 * the selector has none. */
function popoverOpen(): boolean {
  try {
    return document.querySelector('[popover]:popover-open') !== null;
  } catch {
    return false;
  }
}

function onKey(event: KeyboardEvent) {
  if (event.defaultPrevented || event.ctrlKey || event.metaKey || event.altKey) return;
  if (typingTarget(event.target) || modalOpen()) return;
  if (document.activeElement?.closest(ownKeys) || popoverOpen()) return;
  const bar = targetBar();
  const command = bar && commandsOf.get(bar)?.find((c) => matches(c.shortcut, event));
  if (!command) return;
  event.preventDefault();
  command.run();
}

let listeners = 0;

/**
 * Keeps a hover bar's commands for the shortcuts; one listener on the
 * window serves every message while any is shown.
 */
export function useMessageShortcuts(
  bar: { current: Element | null },
  commands: readonly Command[],
) {
  useEffect(() => {
    const el = bar.current;
    if (el) commandsOf.set(el, commands);
  });
  useEffect(() => {
    if (listeners++ === 0) window.addEventListener('keydown', onKey);
    return () => {
      if (--listeners === 0) window.removeEventListener('keydown', onKey);
    };
  }, []);
}
