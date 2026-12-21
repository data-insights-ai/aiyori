// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { grantKey } from '../grants';

type Message = components['schemas']['Message'];

/**
 * The "read: …" line under the reply of an agent that was asked where it
 * is no member (docs/explanation/agents.md, "Where it shows"): what its call could read
 * there, so every reader sees how much of the conversation went to it.
 * Nothing on any other message.
 */
export function ReadGrantLine({ message }: { message: Message }) {
  const { t } = useTranslation();
  const read = message.readGrant;
  if (!read) return null;
  const grant = t(grantKey(read.grant)) + (read.documents ? t('invocations.grant.documents') : '');
  return <p className="hint">{t('invocations.reply.read', { grant })}</p>;
}
