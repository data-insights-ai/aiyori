// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { LiveBlockParams } from '../../slots';

const uuid = '[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}';
const wholeId = new RegExp(`^${uuid}$`, 'i');
const linked = new RegExp(`(?:/messages/|[?&]message=)(${uuid})(?![0-9a-f-])`, 'i');

/** The parameters of the live block `poll`: the poll's message. */
export const isPollParams = (p: LiveBlockParams): p is { messageId: string } =>
  typeof p.messageId === 'string' && wholeId.test(p.messageId);

/** The message a link leads to. */
export const messageIn = (link: string) => linked.exec(link)?.[1]?.toLowerCase();
