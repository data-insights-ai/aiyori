// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { CheckCircle2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { useMe } from '../../identity';
import { ErrorText } from '../../../ui/ErrorText';
import { useNames } from '../../people/directory';
import { type Message, useChannel } from '..';
import { useAcknowledge } from './priority';
import './priority.css';

/**
 * Under a message that asks to be acknowledged: the reader's
 * "Acknowledge", a toggle that stays pressed (pressed again, it takes it
 * back; its name stays, as a toggle's must), with the count, and who
 * acknowledged, as Mattermost shows them. The author asked and cannot
 * acknowledge; a reader outside the channel sees the count only.
 */
export function Acknowledgements({ message }: { message: Message }) {
  const { t } = useTranslation();
  const me = useMe().data?.id ?? '';
  const member = useChannel(message.channelId).data?.role !== undefined;
  const name = useNames();
  const ack = useAcknowledge();
  const list = message.acknowledgements;
  if (!message.priority?.requestAck || list === undefined) return null;
  const mine = list.some((a) => a.userId === me);
  const who = list.map((a) => name(a.userId)).join(', ');
  const count = t('chat.priority.acknowledged', { count: list.length });
  return (
    <div className="msg-acks">
      {member && message.authorId !== me ? (
        <Button
          size="sm"
          variant={mine ? 'secondary' : 'primary'}
          aria-pressed={mine}
          loading={ack.isPending}
          onClick={() => {
            ack.mutate({ message, on: !mine });
          }}
        >
          <CheckCircle2 aria-hidden />
          {t('chat.priority.acknowledge')}
        </Button>
      ) : null}
      <span className="msg-acks-who" title={who}>
        {count}
        {list.length > 0 && `: ${who}`}
      </span>
      <ErrorText error={ack.error} />
    </div>
  );
}
