// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { TextField } from '@data-insights-ai/ui';
import { useQueryClient } from '@tanstack/react-query';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useTopic } from '../../../realtime/useTopic';
import { ErrorText } from '../../../ui/ErrorText';
import { ListStates } from '../../../ui/lists/listStates';
import { FormDialog } from '../../../ui/page/dialogs';
import { isMissing } from '../../../ui/page/missing';
import { useNames } from '../../people/directory';
import { useMe } from '../../identity';
import { type LiveBlockParams, type LiveBlockSettings, slot } from '../../slots';
import { type Message, messageQuery, useMessage, useSealing } from '..';
import { PollMessage } from './PollMessage';
import { isPollParams, messageIn } from './pollParams';

/** Whether a document of a conversation shows this poll: a sealed one only
 * in its own conversation, where the server learns nothing of the text by
 * it, and in an end-to-end encrypted conversation no other. */
const fits = (message: Message, documentIn: string, plain: boolean) =>
  message.sealedPoll
    ? message.channelId === documentIn
    : plain && message.interaction?.poll !== undefined;

/** The live block `poll`: a poll in a document, to vote on as in its
 * message; a sealed one opened, tallied and voted on by this device. */
export function PollBlock({ params, channelId }: { params: LiveBlockParams; channelId: string }) {
  return isPollParams(params) ? <ShownPoll id={params.messageId} documentIn={channelId} /> : null;
}

function ShownPoll({ id, documentIn }: { id: string; documentIn: string }) {
  const { t } = useTranslation();
  const sealing = useSealing(documentIn);
  const { data: message, isPending, error } = useMessage(id);
  // The page follows the document's own channel.
  const elsewhere = message && message.channelId !== documentIn ? message.channelId : undefined;
  useTopic(elsewhere && `channel:${elsewhere}`, undefined, false);
  const gone = message !== undefined || isMissing(error);
  const shown =
    message && !message.deleted && fits(message, documentIn, sealing === 'plain') && message;
  if (!shown)
    return (
      <>
        <ListStates
          pending={isPending || sealing === 'unknown'}
          error={gone ? undefined : <ErrorText error={error} />}
        />
        {gone && sealing !== 'unknown' && <p>{t('chat.poll.live.gone')}</p>}
      </>
    );
  return <PollOf message={shown} />;
}

/** The poll itself, with its votes; a sealed one opened by this device. */
function PollOf({ message }: { message: Message }) {
  const name = useNames();
  const me = useMe().data?.id;
  const { interaction } = message;
  const Body = slot('sealing')[0]?.Body;
  if (message.sealedPoll) return Body && <Body message={message} mine={message.authorId === me} />;
  if (!interaction?.poll) return null;
  return (
    <PollMessage
      message={message}
      interaction={interaction}
      poll={interaction.poll}
      author={name(message.authorId)}
    />
  );
}

/** Asks for the poll a block shows, by the link of its message. */
export function PollSettings({ channelId, params, onDone, onClose }: LiveBlockSettings) {
  const { t } = useTranslation();
  const id = useId();
  const client = useQueryClient();
  const sealing = useSealing(channelId);
  const [link, setLink] = useState(
    params && isPollParams(params) ? `${window.location.origin}/messages/${params.messageId}` : '',
  );
  const [asked, setAsked] = useState<{ pending?: boolean; wrong?: boolean; error?: Error }>({});
  const submit = async () => {
    const messageId = messageIn(link);
    if (!messageId) {
      setAsked({ wrong: true });
      return;
    }
    setAsked({ pending: true });
    try {
      const message = await client.query(messageQuery(messageId));
      if (fits(message, channelId, sealing === 'plain')) onDone({ messageId });
      else setAsked({ wrong: true });
    } catch (error) {
      setAsked({ error: error as Error });
    }
  };
  return (
    <FormDialog
      title={t('chat.poll.live.title')}
      submitLabel={t('chat.poll.live.show')}
      pending={asked.pending === true}
      canSubmit={link.trim() !== ''}
      onSubmit={() => {
        void submit();
      }}
      onClose={onClose}
    >
      <TextField
        id={`${id}-link`}
        label={t('chat.poll.live.link')}
        {...(asked.wrong
          ? {
              hint: t(sealing === 'sealed' ? 'chat.poll.live.wrongSealed' : 'chat.poll.live.wrong'),
              hintTone: 'error' as const,
            }
          : { hint: t('chat.poll.live.hint') })}
        value={link}
        required
        onChange={(event) => {
          setLink(event.target.value);
          setAsked({});
        }}
      />
      {asked.error && isMissing(asked.error) ? (
        <p role="alert">{t('chat.poll.live.gone')}</p>
      ) : (
        <ErrorText error={asked.error ?? null} />
      )}
    </FormDialog>
  );
}
