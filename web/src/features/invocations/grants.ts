// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { InvocationGrant } from './queries';

/** The grants an owner may set, from the least. */
export const grantChoices: readonly InvocationGrant[] = [
  'ids',
  'message',
  'thread',
  'conversation',
];

/** Whether a grant reads more than the message that asks (ADR 0040): the
 * thread, the conversation, or documents. */
export function readsMore(g: { grant: InvocationGrant; documents: boolean }): boolean {
  return g.grant === 'thread' || g.grant === 'conversation' || g.documents;
}

/** A grant in words: the i18n key of its reach, and whether documents
 * follow. */
export function grantKey(grant: string): string {
  return `invocations.grant.${grant}`;
}
