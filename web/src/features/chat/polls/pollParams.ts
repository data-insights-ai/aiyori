// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { isId, type LiveBlockParams, only } from '../../slots';

const uuid = '[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}';
const linked = new RegExp(`(?:/messages/|[?&]message=)(${uuid})(?![0-9a-f-])`, 'i');

/** The parameters of the live block `poll`: the poll's message. */
export const isPollParams = (p: LiveBlockParams): p is { messageId: string } =>
  only(p, ['messageId']) && isId(p.messageId);

/** The message a link leads to. */
export const messageIn = (link: string) => linked.exec(link)?.[1]?.toLowerCase();
