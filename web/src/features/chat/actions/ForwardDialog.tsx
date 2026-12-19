// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Dialog, DialogFooter, Stack, TextArea, toast } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useMe } from '../../identity';
import { ErrorText } from '../../../ui/ErrorText';
import { ChannelPicker, useOpenDirect } from '../channels';
import './messageActions.css';
import { Markdown } from '../markdown';
import { useQuoteMessage } from './messageActionQueries';
import { type Message, ServerText } from '..';
import { PeoplePicker } from '../../people/picker';

/**
 * Forwards a message as a quote with a link back to it: to conversations
 * the person may post in and to people, each in their direct conversation
 * with the person, with a text of their own if they like. The server checks
 * again that the person reads the message and may post in each place.
 */
export function ForwardDialog({ message, onClose }: { message: Message; onClose: () => void }) {
  const { t } = useTranslation();
  const id = useId();
  const me = useMe().data?.id ?? '';
  const [channels, setChannels] = useState<string[]>([]);
  const [people, setPeople] = useState<string[]>([]);
  const [text, setText] = useState('');
  const send = useForward(message, onClose);
  const none = channels.length === 0 && people.length === 0;
  return (
    <Dialog
      open
      onClose={onClose}
      title={t('chat.forward.title')}
      closeLabel={t('chat.thread.close')}
      placement="side"
      size="md"
      onSubmit={(event) => {
        event.preventDefault();
        if (!none) send.run({ channels, people, text });
      }}
    >
      <Stack variant="form">
        <div className="forward-preview" aria-label={t('chat.forward.preview')} role="group">
          <ServerText channelId={message.channelId}>
            <Markdown id={`fwd-${message.id}`} text={message.markdown} />
          </ServerText>
        </div>
        <ChannelPicker
          id={`${id}-channels`}
          label={t('chat.forward.channels')}
          hint={t('chat.forward.channelsHint')}
          me={me}
          values={channels}
          onChange={setChannels}
          writable
        />
        <PeoplePicker
          id={`${id}-people`}
          label={t('chat.forward.people')}
          direct
          values={people}
          onChange={setPeople}
          exclude={[me]}
        />
        <TextArea
          id={`${id}-text`}
          label={t('chat.forward.text')}
          rows={3}
          value={text}
          onChange={(event) => {
            setText(event.target.value);
          }}
        />
        <ErrorText error={send.error} />
      </Stack>
      <DialogFooter>
        <Button variant="secondary" type="button" onClick={onClose}>
          {t('chat.message.cancel')}
        </Button>
        <Button type="submit" disabled={none} loading={send.busy}>
          {t('chat.forward.send')}
        </Button>
      </DialogFooter>
    </Dialog>
  );
}

/** Sends the forward to each place in turn, a person's direct
 * conversation opened first; stops at the first refusal and says so. */
function useForward(message: Message, onDone: () => void) {
  const { t } = useTranslation();
  const quote = useQuoteMessage();
  const direct = useOpenDirect();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<Error | null>(null);
  const run = (to: { channels: string[]; people: string[]; text: string }) => {
    setBusy(true);
    setError(null);
    const all = async () => {
      const places = [...to.channels];
      for (const person of to.people) places.push((await direct.mutateAsync([person])).id);
      for (const channelId of new Set(places))
        await quote.mutateAsync({
          messageId: message.id,
          body: { channelId, ...(to.text.trim() === '' ? {} : { markdown: to.text }) },
        });
    };
    all().then(
      () => {
        setBusy(false);
        toast({ title: t('chat.forward.sent') });
        onDone();
      },
      (e: unknown) => {
        setBusy(false);
        setError(e instanceof Error ? e : new Error(String(e)));
      },
    );
  };
  return { run, busy, error };
}
