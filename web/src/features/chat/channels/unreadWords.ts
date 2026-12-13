// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type TFunction } from 'i18next';

/** What is unread in a conversation, in words: a direct conversation's
 * count, or that a channel has unread messages, which the server does not
 * count (ADR 0032). */
export function unreadWords(t: TFunction, count: number, news: boolean): string[] {
  if (count > 0) return [t('navigation.unread', { count })];
  return news ? [t('navigation.unreadSome')] : [];
}
